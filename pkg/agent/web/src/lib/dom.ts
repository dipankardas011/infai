export const dataURL = (image: { media_type: string; data: string }) => `data:${image.media_type};base64,${image.data}`;

export function download(name: string, url: string) {
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  link.click();
}

// navigator.clipboard needs a secure context, which a remote http host is not.
export async function copy(text: string, host: HTMLElement) {
  if (navigator.clipboard) return navigator.clipboard.writeText(text);
  const area = document.createElement("textarea");
  area.value = text;
  // Inside the modal dialog, or it could not be selected.
  host.append(area);
  area.select();
  const done = document.execCommand("copy");
  area.remove();
  if (!done) throw new Error("copy refused");
}
