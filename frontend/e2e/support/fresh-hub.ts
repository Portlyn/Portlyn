import { type ChildProcess, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

const binary = path.resolve(process.env.PORTLYN_E2E_BINARY || path.join(__dirname, "../../../portlyn"));

/** A second hub that nobody has set up, next to the one of the suite. With a certificate it also speaks HTTPS. */
export async function startFreshHub(baseURL: string, certificate?: { cert: string; key: string }) {
  const port = Number(new URL(baseURL).port) + 5;
  const folder = mkdtempSync(path.join(tmpdir(), "portlyn-e2e-hub-"));
  let log = "";
  const { PATH, HOME } = process.env;
  const hub: ChildProcess = spawn(binary, [], {
    cwd: folder,
    env: {
      PATH,
      HOME,
      HTTP_ADDR: `127.0.0.1:${port + 1}`,
      PROXY_HTTP_ADDR: `:${port}`,
      ...(certificate
        ? { PROXY_HTTPS_ADDR: `:${port + 2}`, TLS_CERT_FILE: certificate.cert, TLS_KEY_FILE: certificate.key }
        : { PROXY_HTTPS_ADDR: "" }),
      DATABASE_PATH: path.join(folder, "portlyn.db"),
      CERTIFICATE_STORAGE_DIR: path.join(folder, "certificates"),
      ACME_ENABLED: "false",
      UPDATE_CHECK: "false",
      PORTLYN_DOCKER_HOST: "off",
      REQUIRE_MFA_FOR_ADMINS: "false"
    } as unknown as NodeJS.ProcessEnv
  });
  const ended = new Promise((resolve) => hub.once("exit", resolve));
  const keep = (chunk: Buffer) => (log += chunk.toString());
  hub.stdout?.on("data", keep);
  hub.stderr?.on("data", keep);

  const deadline = Date.now() + 30_000;
  const printed = () => /https?:\/\/\S+\/setup\S*/.exec(log)?.[0];
  while (!printed()) {
    if (hub.exitCode !== null || Date.now() > deadline) {
      hub.kill();
      rmSync(folder, { recursive: true, force: true });
      throw new Error(`the hub printed no setup link:\n${log}`);
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  const setupLink = new URL(printed()!.replace(/["\\].*$/, ""));
  const url = certificate ? `https://localhost:${port + 2}` : `http://localhost:${port}`;
  return {
    url,
    /** The link of the log, on the address of the test. The setup never has a certificate yet. */
    setupLink: `http://localhost:${port}${setupLink.pathname}${setupLink.search}${setupLink.hash}`,
    log: () => log,
    close: async () => {
      hub.kill();
      await ended;
      rmSync(folder, { recursive: true, force: true });
    }
  };
}
