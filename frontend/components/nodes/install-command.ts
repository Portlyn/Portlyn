import { getApiBaseUrl } from "@/lib/api";

const IMAGE = "ghcr.io/portlyn/portlyn-nodeagent:latest";
const SOCKET = "/var/run/docker.sock";
const WINDOWS_BINARY = "https://github.com/portlyn/portlyn/releases/latest/download/portlyn-nodeagent-windows-amd64.exe";

export type InstallMethod = "script" | "docker" | "windows";

function shell(value: string) {
  return `'${value.replace(/'/g, `'"'"'`)}'`;
}

function powerShell(value: string) {
  return `'${value.replace(/'/g, "''")}'`;
}

export function hubUrl() {
  const configured = getApiBaseUrl();
  if (configured) {
    return configured;
  }
  const current = new URL(window.location.origin);
  if (["localhost", "127.0.0.1"].includes(current.hostname) && current.port === "3000") {
    current.port = "8080";
  }
  return current.origin;
}

/** Without a name the agent uses the hostname of its machine. */
export function installCommand(method: InstallMethod, hub: string, token: string, name?: string, containers = false) {
  if (method === "script") {
    const args = [`--token ${shell(token)}`, name && `--name ${shell(name)}`, containers && "--docker"].filter(Boolean).join(" ");
    return `curl -fsSL ${shell(`${hub}/install.sh`)} | sudo sh -s -- ${args}`;
  }
  const quote = method === "docker" ? shell : powerShell;
  const host = method === "docker" ? '"$(hostname)"' : "$env:COMPUTERNAME";
  const args = `--api ${quote(hub)} --token ${quote(token)} --name ${name ? quote(name) : host}`;
  if (method === "docker") {
    const socket = containers ? ` -v ${SOCKET}:${SOCKET} --group-add "$(stat -c %g ${SOCKET})"` : "";
    return `docker run -d --restart unless-stopped --name portlyn-nodeagent -v portlyn-nodeagent:/data${socket} ${IMAGE} ${args}`;
  }
  return `Invoke-WebRequest ${WINDOWS_BINARY} -OutFile portlyn-nodeagent.exe\n.\\portlyn-nodeagent.exe ${args}`;
}
