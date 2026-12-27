import type { TerminalNotice } from "./terminalCopyPaste";
import { APIError } from "@/api/types";

/** The daemon's limit (maxPhotoBytes), checked here before a phone uploads in vain. */
export const MAX_PHOTO_BYTES = 20 * 1024 * 1024;

/** What agents read. Anything else, such as an iPhone's HEIC, is turned into a JPEG first. */
const READABLE = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);

/** Throws an Error whose message is for the user. */
export async function readablePhoto(file: File): Promise<Blob> {
  const photo = READABLE.has(file.type) ? file : await toJpeg(file);
  if (photo.size > MAX_PHOTO_BYTES) throw new Error("It is larger than 20 MB.");
  return photo;
}

async function toJpeg(file: File): Promise<Blob> {
  let picture: ImageBitmap;
  try {
    picture = await createImageBitmap(file);
  } catch {
    throw new Error("This browser cannot read that kind of picture. Save it as a JPEG or PNG first.");
  }
  const canvas = document.createElement("canvas");
  canvas.width = picture.width;
  canvas.height = picture.height;
  canvas.getContext("2d")?.drawImage(picture, 0, 0);
  picture.close();
  return new Promise((resolve, reject) => {
    const done = (jpeg: Blob | null) => (jpeg ? resolve(jpeg) : reject(new Error("The picture is too large to convert.")));
    canvas.toBlob(done, "image/jpeg", 0.9);
  });
}

/** Whether it is unknown if the photo arrived: fetch throws this when no answer came. */
const isAnswerLost = (error: unknown) => error instanceof TypeError;

function reason(error: unknown): string {
  if (error instanceof APIError && (error.status === 404 || error.status === 409)) return "The session has no live terminal any more.";
  if (isAnswerLost(error)) return "The connection was lost. Check the input box before you try again: the photo may be there.";
  return error instanceof Error ? error.message : String(error);
}

const count = (n: number) => (n === 1 ? "photo" : `${n} photos`);

export type SendPhotos = (
  photos: File[],
  send: (photo: Blob) => Promise<void>,
  onNotice: (notice: TerminalNotice) => void,
) => Promise<void>;

/** Makes a queue that sends photos one after the other, so they arrive in the order they were
 *  given, also when more come meanwhile. */
export function createPhotoQueue(): SendPhotos {
  let last = Promise.resolve();
  const sendAll: SendPhotos = async (photos, send, onNotice) => {
    onNotice({ text: `Uploading ${count(photos.length)}…`, pending: true });
    const failures: unknown[] = [];
    for (const photo of photos) {
      try {
        await send(await readablePhoto(photo));
      } catch (error) {
        failures.push(error);
      }
    }
    if (failures.length === 0) {
      onNotice({ text: photos.length === 1 ? "Photo added. It goes with your next message." : `${photos.length} photos added. They go with your next message.` });
      return;
    }
    const which = photos.length === 1 ? "The photo" : `${failures.length} of ${photos.length} photos`;
    const outcome = failures.some(isAnswerLost) ? "may not have been added" : failures.length === 1 ? "was not added" : "were not added";
    onNotice({ text: `${which} ${outcome}. ${[...new Set(failures.map(reason))].join(" ")}`, failed: true });
  };
  return (photos, send, onNotice) => (last = last.then(() => sendAll(photos, send, onNotice)));
}
