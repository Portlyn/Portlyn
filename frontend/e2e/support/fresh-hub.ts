import { type ChildProcess, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

const binary = path.resolve(process.env.PORTLYN_E2E_BINARY || path.join(__dirname, "../../../portlyn"));

/** A second hub that nobody has set up, next to the one of the suite. */
export async function startFreshHub(baseURL: string) {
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
      PROXY_HTTPS_ADDR: "",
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
  let link: string | undefined;
  while (!(link = /https?:\/\/\S+\/setup\S*/.exec(log)?.[0])) {
    if (hub.exitCode !== null || Date.now() > deadline) {
      hub.kill();
      throw new Error(`the hub printed no setup link:\n${log}`);
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  const setupLink = new URL(link.replace(/["\\].*$/, ""));
  return {
    url: `http://localhost:${port}`,
    /** The link of the log, on the address of the test. */
    setupLink: `http://localhost:${port}${setupLink.pathname}${setupLink.search}${setupLink.hash}`,
    log: () => log,
    close: async () => {
      hub.kill();
      await ended;
      rmSync(folder, { recursive: true, force: true });
    }
  };
}
