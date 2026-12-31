import { createSign, generateKeyPairSync, randomUUID } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer } from "node:https";
import type { AddressInfo } from "node:net";
import path from "node:path";

export type Person = { sub: string; email: string; name: string; groups?: string[] };

/** Where scripts/e2e-hub.sh runs the hub. */
export const hubFolder = path.resolve(process.env.PORTLYN_E2E_DIR || path.join(__dirname, "../../../.tmp/e2e"));

const encode = (value: unknown) => Buffer.from(JSON.stringify(value)).toString("base64url");

/** A single sign-on provider that lets everybody in as `person`. */
export async function startProvider(clientID: string, clientSecret: string, person: Person) {
  const { privateKey, publicKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
  const file = (name: string) => readFileSync(path.join(hubFolder, name));
  const address = file("provider.address").toString().trim();
  const codes = new Map<string, { nonce: string; redirect: string }>();
  let issuer = "";
  const provider = { issuer: "", person, close: () => new Promise((resolve) => server.close(resolve)) };

  const server = createServer({ key: file("provider.key"), cert: file("provider.pem") }, (request, response) => {
    const url = new URL(request.url ?? "/", issuer);
    const json = (body: unknown, status = 200) => response.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(body));
    switch (url.pathname) {
      case "/.well-known/openid-configuration":
        return json({
          issuer,
          authorization_endpoint: `${issuer}/authorize`,
          token_endpoint: `${issuer}/token`,
          jwks_uri: `${issuer}/keys`,
          userinfo_endpoint: `${issuer}/userinfo`,
          response_types_supported: ["code"],
          subject_types_supported: ["public"],
          id_token_signing_alg_values_supported: ["RS256"]
        });
      case "/keys":
        return json({ keys: [{ ...publicKey.export({ format: "jwk" }), kid: "test", alg: "RS256", use: "sig" }] });
      case "/authorize": {
        const redirect = url.searchParams.get("redirect_uri") ?? "";
        if (url.searchParams.get("client_id") !== clientID) return json({ error: "unauthorized_client" }, 400);
        const code = randomUUID();
        codes.set(code, { nonce: url.searchParams.get("nonce") ?? "", redirect });
        const back = new URL(redirect);
        back.searchParams.set("code", code);
        back.searchParams.set("state", url.searchParams.get("state") ?? "");
        return response.writeHead(302, { Location: back.href }).end();
      }
      case "/token": {
        let body = "";
        request.on("data", (chunk) => (body += chunk));
        return request.on("end", () => {
          const form = new URLSearchParams(body);
          const [user, secret] = Buffer.from((request.headers.authorization ?? "").replace("Basic ", ""), "base64").toString().split(":");
          const known = codes.get(form.get("code") ?? "");
          codes.delete(form.get("code") ?? "");
          if ((secret ?? form.get("client_secret")) !== clientSecret || (user || form.get("client_id")) !== clientID || known?.redirect !== form.get("redirect_uri")) {
            return json({ error: "invalid_grant" }, 400);
          }
          const now = Math.floor(Date.now() / 1000);
          const claims = { iss: issuer, aud: clientID, iat: now, exp: now + 300, nonce: known?.nonce, email_verified: true, ...provider.person };
          const signed = `${encode({ alg: "RS256", kid: "test", typ: "JWT" })}.${encode(claims)}`;
          const signature = createSign("RSA-SHA256").update(signed).sign(privateKey).toString("base64url");
          json({ access_token: randomUUID(), token_type: "Bearer", expires_in: 300, id_token: `${signed}.${signature}` });
        });
      }
      case "/userinfo":
        return json({ email_verified: true, ...provider.person });
      default:
        return json({ error: "not_found" }, 404);
    }
  });
  await new Promise<void>((resolve) => server.listen(0, address, resolve));
  issuer = `https://${address}:${(server.address() as AddressInfo).port}`;
  provider.issuer = issuer;
  return provider;
}
