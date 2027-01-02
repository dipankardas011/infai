import { useRef } from "react";
import type { ChatImage } from "../../lib/types";

// vision.MaxImages, MaxImageBytes, MaxTotalBytes.
const maxImages = 4;
const maxImageBytes = 5 << 20;
const maxTotalBytes = 16 << 20;

export type Attachment = ChatImage & { bytes: number };

// Reads files into the images to send, within the server's limits.
export function useAttachments(
  images: Attachment[],
  setImages: (images: Attachment[]) => void,
  acceptsImages: boolean,
  onError: (message: string) => void,
) {
  // Files are read one by one; the limits count those already taken.
  const staged = useRef<Attachment[]>([]);
  staged.current = images;

  return async (files: Iterable<File>) => {
    for (const file of files) {
      if (!acceptsImages) return onError("This model does not support image input.");
      if (file.type !== "image/png" && file.type !== "image/jpeg") return onError("Only PNG and JPEG images can be attached.");
      if (file.size > maxImageBytes) return onError(`${file.name} exceeds the 5 MB image limit.`);
      const url = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(reader.result as string);
        reader.onerror = () => reject(reader.error);
        reader.readAsDataURL(file);
      });
      const current = staged.current;
      if (current.length >= maxImages) return onError(`At most ${maxImages} images can be attached.`);
      if (current.reduce((sum, i) => sum + i.bytes, file.size) > maxTotalBytes) return onError("The images exceed 16 MB in total.");
      staged.current = [
        ...current,
        { name: file.name, media_type: file.type, data: url.slice(url.indexOf(",") + 1), bytes: file.size },
      ];
      setImages(staged.current);
    }
  };
}
