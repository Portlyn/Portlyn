/** WireGuard takes the tunnel name from the file name and refuses spaces and more than 15 characters. */
export function configFileName(device: string) {
  const name = device
    .normalize("NFKD")
    .replace(/[\u0300-\u036f]/g, "")
    .replace(/[^a-zA-Z0-9_=+.-]+/g, "-")
    .replace(/^[-.]+/, "")
    .slice(0, 15)
    .replace(/[-.]+$/, "");
  return `${name || "portlyn"}.conf`;
}

export function downloadText(fileName: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = fileName;
  link.click();
  URL.revokeObjectURL(url);
}
