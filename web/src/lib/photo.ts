import { HTTP } from "./mode";

export const MAX_PHOTO_MB = 10;
// The demo keeps photos in localStorage, which holds only about 5 MB. For the API they stay sharp but still travel over factory Wi-Fi.
const [SIDE, QUALITY] = HTTP ? [2000, 0.85] : [900, 0.7];
/** Validates a photo, then shrinks it. */
export async function readPhoto(file: File): Promise<{ name: string; dataUrl: string }> {
  if (!["image/jpeg", "image/png", "image/webp"].includes(file.type)) throw new Error(`${file.name}: รองรับเฉพาะ JPG, PNG, WebP`);
  if (file.size > MAX_PHOTO_MB * 1024 * 1024) throw new Error(`${file.name}: ใหญ่เกิน ${MAX_PHOTO_MB} MB`);
  const bmp = await createImageBitmap(file).catch(() => { throw new Error(`${file.name}: เปิดรูปไม่ได้`); });
  const k = Math.min(1, SIDE / Math.max(bmp.width, bmp.height));
  const c = document.createElement("canvas"); c.width = Math.max(1, Math.round(bmp.width * k)); c.height = Math.max(1, Math.round(bmp.height * k));
  c.getContext("2d")!.drawImage(bmp, 0, 0, c.width, c.height); bmp.close();
  return { name: file.name, dataUrl: c.toDataURL("image/jpeg", QUALITY) };
}
