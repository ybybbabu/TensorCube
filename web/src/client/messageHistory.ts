import type { ChatMessage } from "../components/ConversationSidebar";
import type { TurnBlock } from "../state/runtimeReducer";

export function normalizeLegacySkillPrompt(text: string) {
  const header = "## Active Agent Skills (MANDATORY)";
  const marker = "\n## Original user request\n";
  if (!text.includes(header)) return text;
  const index = text.lastIndexOf(marker);
  if (index < 0) return text;
  const original = text.slice(index + marker.length).trim();
  return original || text;
}

// A stored assistant turn is one row per assistant step and per tool call. The
// UI renders one assistant message per turn, so group those rows back into a
// single message with ordered blocks, the same shape the live stream appends
// when a turn ends.
export function groupStoredMessages(messages: ChatMessage[]): ChatMessage[] {
  const grouped: ChatMessage[] = [];
  for (const message of repairLegacySteps(messages)) {
    if (message.kind !== "assistant_step" && message.kind !== "tool_call") {
      grouped.push(message);
      continue;
    }
    // A tool result row is stored when the tool finishes, which can be after
    // the model produced later steps — a tool that finishes while the final
    // answer streams lands after it in row order. Attach the row to the
    // group of the step that issued the call, not to whichever row precedes it.
    if (message.kind === "tool_call") {
      // The issuing step is identified by the call ids its envelope declared
      // (stepToolCalls) or by tool blocks already attached to a group.
      const owner = message.toolActivities?.map((activity) => activity.id) ?? [];
      const ownerGroup = owner.length
        ? grouped.findIndex((current) => current.role === "assistant"
          && current.turnId === message.turnId
          && (owner.some((id) => current.stepToolCalls?.includes(id))
            || (current.blocks ?? []).some((block) => block.kind === "tool" && owner.includes(block.activity.id))))
        : -1;
      if (ownerGroup >= 0) {
        grouped[ownerGroup] = mergeAssistantTurn(grouped[ownerGroup], message);
        continue;
      }
    }
    const current = grouped.at(-1);
    if (current?.role === "assistant" && current.turnId && current.turnId === message.turnId) {
      grouped[grouped.length - 1] = mergeAssistantTurn(current, message);
      continue;
    }
    const { kind: _kind, stepId: _stepId, stepIndex: _stepIndex, ...turn } = message;
    grouped.push(mergeAssistantTurn({ ...turn, text: "", thought: undefined, toolActivities: undefined, blocks: [] }, message));
  }
  return grouped;
}

// Turns recorded before steps were keyed by model output hold one output
// twice: a row streamed while the model was speaking, then the snapshot row
// that also carries the tool calls. That pair is exactly a step without tool
// calls followed by a step repeating its text, which a correct turn never has.
// The snapshot row is kept because it is the authoritative one.
// The streamed row is cut off at a checkpoint, so it can also be a shorter,
// text-less prefix of the next row's thinking rather than an equal copy.
function dropStreamedDuplicates(messages: ChatMessage[]): ChatMessage[] {
  return messages.filter((message, index) => {
    const next = messages[index + 1];
    if (message.kind !== "assistant_step" || next?.kind !== "assistant_step" || next.turnId !== message.turnId) return true;
    if (message.stepToolCalls?.length) return true;
    const thought = message.thought?.trim();
    if (!thought && !message.text) return true;
    const sameText = next.text === message.text;
    if (sameText && (next.thought ?? "") === (message.thought ?? "")) return false;
    const cutOffThinking = !message.text
      && Boolean(thought)
      && (next.thought ?? "").startsWith(thought ?? "")
      && (next.thought ?? "").length > (thought ?? "").length;
    return !cutOffThinking;
  });
}

// The same recordings had the whole turn's text written over their last step,
// so that step repeats everything said before it. Its own words are only what
// follows the text of the earlier steps of the turn. A real step never starts
// with the words of two earlier steps, so that is what tells them apart: one
// earlier step is not enough, because a model may legitimately repeat itself.
function dropAccumulatedPrefix(messages: ChatMessage[]): ChatMessage[] {
  const spoken = new Map<string, { text: string; steps: number }>();
  return messages.map((message) => {
    if (message.kind !== "assistant_step") return message;
    const earlier = spoken.get(message.turnId ?? "") ?? { text: "", steps: 0 };
    const accumulated = earlier.steps >= 2 && earlier.text !== "" && message.text.startsWith(earlier.text);
    const own = accumulated ? message.text.slice(earlier.text.length) : message.text;
    if (own) spoken.set(message.turnId ?? "", { text: earlier.text + own, steps: earlier.steps + 1 });
    return own === message.text ? message : { ...message, text: own };
  });
}

// The thinking of such a step was overwritten the same way. It is either an
// exact copy of one earlier step's thinking, or the thinking of the earlier
// steps of the turn joined back to back. A copy has nothing of its own; a
// joined one keeps only the part after the last earlier thought it repeats.
// For the joined form two earlier thoughts must be found in order, because a
// genuine thought may well continue from where the previous one stopped.
function dropAccumulatedThinking(messages: ChatMessage[]): ChatMessage[] {
  const earlier = new Map<string, string[]>();
  return messages.map((message) => {
    const thought = message.thought?.trim() ? message.thought : undefined;
    if (message.kind !== "assistant_step" || thought === undefined) return message;
    const turn = message.turnId ?? "";
    const seen = earlier.get(turn) ?? [];
    if (seen.includes(thought)) return { ...message, thought: undefined };
    let end = 0;
    let matched = 0;
    for (const previous of seen) {
      const at = thought.indexOf(previous, end);
      if (at < 0) continue;
      end = at + previous.length;
      matched++;
    }
    const own = matched >= 2 ? thought.slice(end).trim() : "";
    if (!own) earlier.set(turn, [...seen, thought]);
    return own ? { ...message, thought: own } : message;
  });
}

function repairLegacySteps(messages: ChatMessage[]): ChatMessage[] {
  return dropAccumulatedThinking(dropAccumulatedPrefix(dropStreamedDuplicates(messages)));
}

function mergeAssistantTurn(current: ChatMessage, next: ChatMessage): ChatMessage {
  const blocks: TurnBlock[] = [...(current.blocks ?? [])];
  let toolActivities = current.toolActivities;
  let finalText = current.text;
  let thought = current.thought;
  // Where each step's own blocks end, so a tool that finishes after later
  // steps can be spliced in at its step instead of appended after the reply.
  const stepEnds: Record<string, number> = { ...(current.stepEnds ?? {}) };
  if (next.kind === "assistant_step") {
    if (next.blocks?.length) blocks.push(...next.blocks);
    if (next.thought?.trim()) blocks.push({ kind: "thought", text: next.thought });
    if (next.text) blocks.push({ kind: "text", text: next.text });
    // The reply text is the text of the last step, which is the one without tool calls.
    finalText = next.text;
    thought = next.thought ?? thought;
    for (const call of next.stepToolCalls ?? []) stepEnds[call] = blocks.length;
  } else {
    for (const activity of next.toolActivities ?? []) {
      const insertAt = stepEnds[activity.id];
      if (insertAt === undefined) {
        blocks.push({ kind: "tool", activity });
      } else {
        blocks.splice(insertAt, 0, { kind: "tool", activity });
        for (const call of Object.keys(stepEnds)) {
          if (stepEnds[call] >= insertAt) stepEnds[call] += 1;
        }
      }
      toolActivities = [...(toolActivities ?? []), activity];
    }
  }
  return { ...current, blocks, toolActivities, text: finalText, thought, stepEnds, status: next.status || current.status, turnStatus: next.turnStatus || current.turnStatus, lastServerMessageId: next.serverMessageId ?? current.lastServerMessageId };
}

export function mergeMessages(existing: ChatMessage[], incoming: ChatMessage[]) {
  const merged = [...existing];
  const lastTextIndex = new Map<string, number>();
  incoming.forEach((message, index) => {
    lastTextIndex.set(`${message.role}\u0000${message.text}`, index);
  });
  for (const message of incoming) {
    // A raw step or tool row is one of several records of a turn.
    const structured = message.kind === "assistant_step" || message.kind === "tool_call";
    const userMessage = message.kind === "user" || message.role === "user";
    let index = merged.findIndex((current) => current.id === message.id
      || (Boolean(message.serverMessageId) && current.serverMessageId === message.serverMessageId)
      // A live-streamed assistant message has a local id and no server row.
      // Replace it with the grouped history message of the same turn instead of
      // showing the reply twice.
      || (!structured && message.role === "assistant" && Boolean(message.turnId)
        && current.role === "assistant" && current.turnId === message.turnId
        && !current.serverMessageId && !current.kind)
      // Raw rows of one turn differ by step, so they must never replace each other.
      || (structured
        && Boolean(message.turnId)
        && current.turnId === message.turnId
        && current.kind === message.kind
        && current.stepId === message.stepId));
    // Reconcile optimistic messages without collapsing identical text from different turns.
    if (index < 0) {
      const textKey = `${message.role}\u0000${message.text}`;
      const isLastTextOccurrence = lastTextIndex.get(textKey) === incoming.indexOf(message);
      if (userMessage && isLastTextOccurrence) {
        index = merged.findIndex((current) => !current.turnId && !current.serverMessageId
          && current.role === message.role && current.text === message.text);
      }
    }
    if (index < 0) merged.push(message);
    else merged[index] = { ...merged[index], ...message, id: merged[index].id };
  }
  return merged.sort((left, right) => left.createdAt - right.createdAt);
}

export function resolveRevisionMessage(message: ChatMessage, stored: ChatMessage[]) {
  const latest = [...stored].reverse().find((item) => item.role === "user");
  // A locally-added message carries a client turn id that no stored row has.
  // Requiring it to match would reject exactly the message being edited after
  // a failed turn, so an unknown turn id falls back to matching by text.
  const turnIdIsLocal = Boolean(message.turnId) && !stored.some((item) => item.turnId === message.turnId);
  const matches = latest && (latest.id === (message.serverMessageId ?? message.id)
    || (message.turnId && !turnIdIsLocal ? latest.turnId === message.turnId : !message.serverMessageId && latest.text === message.text));
  if (!matches) throw new Error("最后一条用户消息尚未同步或已发生变化，请刷新对话后重试。");
  return latest.serverMessageId ?? latest.id;
}
