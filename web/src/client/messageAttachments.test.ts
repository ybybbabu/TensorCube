import { expect, test } from "vitest";
import { PRODUCT_ID } from "./branding";
import { imagePreviewSource, restoreMessageAttachments } from "./messageAttachments";

const attachmentDirectory = `.${PRODUCT_ID}/attachments`;
const legacyImageBlock = "[用户附件]\n附件：screen.webp（image/webp，3 bytes）\n"
  + `已保存到当前工作区：${attachmentDirectory}/123-0-screen.webp\n请使用文件工具读取或处理该附件。`;
const image = { mime_type: "image/webp", data_base64: "YWJj" };

test.each(["看下这张图片", ""])("移除旧版附件说明并恢复图片附件 %j", (prompt) => {
  const stored = prompt ? `${prompt}\n\n${legacyImageBlock}` : legacyImageBlock;
  const result = restoreMessageAttachments(stored, [image]);
  expect(result.text).toBe(prompt);
  expect(result.attachments).toEqual([{ name: "screen.webp", mime_type: "image/webp", size: 3 }]);
  expect(result.images).toEqual([{ ...image, name: "screen.webp", size: 3 }]);
  expect(imagePreviewSource(result.images[0])).toBe("data:image/webp;base64,YWJj");
});

test("从独立图片字段恢复文件名，保留用户自己输入的附件标题", () => {
  const prompt = "复核以下内容\n\n[用户附件]\n文字说明";
  const result = restoreMessageAttachments(prompt, [{ ...image, name: "design.webp" }]);
  expect(result.text).toBe(prompt);
  expect(result.attachments).toEqual([{ name: "design.webp", mime_type: "image/webp", size: 3 }]);
});

test.each([`/home/test/${attachmentDirectory}/owner/chat/upload-123/0-notes.txt`, `C:/${attachmentDirectory}/owner/chat/upload-123/0-notes.txt`])("从新附件目录恢复文件引用 %s", (path) => {
  const saved = `整理文档\n\n[用户附件]\n附件：notes.txt（text/plain，3 bytes）\n附件路径：${path}\n请使用文件工具读取或处理该附件。`;
  const restored = restoreMessageAttachments(saved, []);
  expect(restored.text).toBe("整理文档");
  expect(restored.files).toEqual([{ name: "notes.txt", mime_type: "text/plain", size: 3, path }]);
});

test("重新发送的旧附件仍可恢复", () => {
  const stored = legacyImageBlock.replace("已保存到当前工作区", "附件路径");
  expect(restoreMessageAttachments(stored, []).files[0]?.path).toBe(`${attachmentDirectory}/123-0-screen.webp`);
});
