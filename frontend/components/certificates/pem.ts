export interface PemPayload {
  certificate_pem: string;
  private_key_pem: string;
}

const BLOCK = /-----BEGIN ([A-Z0-9 ]+)-----[\s\S]+?-----END \1-----/g;

/** Sorts the parts of one or more files into certificates and the key. */
export function splitPem(text: string): PemPayload {
  const certificates: string[] = [];
  const keys: string[] = [];
  for (const match of text.matchAll(BLOCK)) {
    if (match[1].endsWith("PRIVATE KEY")) keys.push(match[0]);
    else if (match[1] === "CERTIFICATE") certificates.push(match[0]);
  }
  return { certificate_pem: certificates.join("\n"), private_key_pem: keys[0] ?? "" };
}
