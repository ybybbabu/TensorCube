import type { ImageInput, InputAttachment } from "./contracts";
import type { UploadedConversationAttachment } from "./conversationClient";
import { PRODUCT_ID } from "./branding";

// 只识别程序生成的完整末尾附件区块，包括旧版工作区路径。
export function restoreMessageAttachments(text: string, storedImages: unknown) {
  const marker = "[用户附件]\n";
  const separator = `\n\n${marker}`;
  const separatorIndex = text.lastIndexOf(separator);
  const markerIndex = separatorIndex >= 0 ? separatorIndex + 2 : text.startsWith(marker) ? 0 : -1;
  const uploaded: UploadedConversationAttachment[] = [];
  if (markerIndex >= 0) {
    const blocks = text.slice(markerIndex + marker.length).split("\n\n");
    const pattern = /^附件：([^\r\n]+)（([^，\r\n]*)，(\d+) bytes）\n(?:已保存到当前工作区|附件路径)：([^\r\n]+)\n请使用文件工具读取或处理该附件。$/u;
    const matches = blocks.map((block) => pattern.exec(block));
    if (matches.every((match): match is RegExpExecArray => match !== null && isAttachmentPath(match[4]))) {
      text = text.slice(0, markerIndex).trimEnd();
      for (const [, name, mime_type, size, path] of matches) {
        uploaded.push({ name, mime_type, size: Number(size), path });
      }
    }
  }

  const images: InputAttachment[] = [];
  const matchedLabels = new Set<number>();
  if (Array.isArray(storedImages)) {
    for (const value of storedImages) {
      if (!value || typeof value !== "object") continue;
      const image = value as Partial<ImageInput>;
      const { mime_type, data_base64 } = image;
      if (typeof mime_type !== "string" || !mime_type.startsWith("image/") || typeof data_base64 !== "string" || !data_base64) continue;
      const size = Math.floor(data_base64.length * 3 / 4) - (data_base64.endsWith("==") ? 2 : data_base64.endsWith("=") ? 1 : 0);
      const legacyIndex = uploaded.findIndex((label, index) => !matchedLabels.has(index)
        && label.mime_type === mime_type && label.size === size && (!image.name || label.name === image.name));
      if (legacyIndex >= 0) matchedLabels.add(legacyIndex);
      const name = (typeof image.name === "string" && image.name) || uploaded[legacyIndex]?.name || `图片 ${images.length + 1}`;
      images.push({ name, mime_type, size, data_base64 });
    }
  }
  const files = uploaded.filter((_, index) => !matchedLabels.has(index));
  const attachments = [
    ...images.map(({ name, mime_type, size }) => ({ name, mime_type, size })),
    ...files.map(({ name, mime_type, size }) => ({ name, mime_type, size })),
  ];
  return { text, attachments, images, files };
}

function isAttachmentPath(path: string) {
  const directory = `.${PRODUCT_ID}/attachments/`;
  return path.startsWith(directory)
    || (/^(?:\/|[A-Za-z]:\/)/u.test(path) && path.includes(`/${directory}`));
}

export function imagePreviewSource(image: Pick<InputAttachment, "mime_type" | "data_base64">) {
  if (!/^image\/(?:png|jpeg|gif|webp|avif|bmp)$/u.test(image.mime_type)) return undefined;
  return `data:${image.mime_type};base64,${image.data_base64}`;
}
