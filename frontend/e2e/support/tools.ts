import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { createInterface } from "node:readline";

const root = path.resolve(__dirname, "../../..");

export const SSH_USER = "lena";
export const SSH_PASSWORD = "terminal-secret";

/** The SSH server and the country file, both written in Go. */
export async function startTools() {
  const folder = mkdtempSync(path.join(tmpdir(), "portlyn-e2e-"));
  const binary = path.join(folder, "tools");
  const countries = path.join(folder, "countries.mmdb");
  try {
    execFileSync("go", ["build", "-o", binary, "./scripts/e2e-tools"], { cwd: root, stdio: "inherit" });
  } catch (error) {
    rmSync(folder, { recursive: true, force: true });
    throw error;
  }
  const server = spawn(binary, [countries, SSH_USER, SSH_PASSWORD], { stdio: ["ignore", "pipe", "inherit"] });
  const port = await new Promise<number>((resolve, reject) => {
    server.once("exit", (code) => reject(new Error(`the SSH server ended with ${code}`)));
    createInterface(server.stdout).once("line", (line) => resolve(Number(line)));
  });
  return {
    sshPort: port,
    countries,
    close: () => {
      server.kill();
      rmSync(folder, { recursive: true, force: true });
    }
  };
}

export type Tools = Awaited<ReturnType<typeof startTools>>;
