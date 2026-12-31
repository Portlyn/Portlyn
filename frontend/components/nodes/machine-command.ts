import { splitEndpoint } from "@/components/nodes/nodes";
import { getApiBaseUrl } from "@/lib/api";

const IMAGE = "ghcr.io/portlyn/portlyn-nodeagent:latest";
const CONTAINER = "portlyn-nodeagent";
const SOCKET = "/var/run/docker.sock";

export type InstallMethod = "script" | "docker" | "compose" | "windows";

export const installMethods: Array<{ value: InstallMethod; label: string }> = [
  { value: "script", label: "Linux, macOS" },
  { value: "docker", label: "Docker" },
  { value: "compose", label: "NAS" },
  { value: "windows", label: "Windows" }
];

function shell(value: string) {
  return `'${value.replace(/'/g, `'"'"'`)}'`;
}

function powerShell(value: string) {
  return `'${value.replace(/'/g, "''")}'`;
}

/** Compose reads $ as the start of a variable. */
function yaml(value: string) {
  return JSON.stringify(value).replace(/\$/g, "$$$$");
}

const isLocal = (host: string) => host === "localhost" || host.endsWith(".localhost") || /^127\./.test(host) || host === "[::1]";

/**
 * The address other machines reach the hub at. Whoever opened the dashboard on
 * the server itself needs another one than the browser shows.
 */
export function hubAddress(origin: string, setupCommand: string, endpoint?: string) {
  const current = new URL(origin);
  if (!isLocal(current.hostname)) {
    return current.origin;
  }
  const configured = /https?:\/\/[^\s'"/]+/.exec(setupCommand)?.[0];
  if (configured && !isLocal(new URL(configured).hostname)) {
    return configured;
  }
  const { host } = splitEndpoint(endpoint);
  if (host && !isLocal(host)) {
    current.hostname = host.includes(":") ? `[${host}]` : host;
  }
  return current.origin;
}

export function browserOrigin() {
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

/** The other systems have no group that may use Docker. */
export const findsContainers = (method: InstallMethod) => method === "script" || method === "docker";

/** Without a name the agent uses the hostname of its machine. */
export function installCommand(method: InstallMethod, hub: string, token: string, name?: string, containers = false) {
  switch (method) {
    case "script": {
      const args = [`--token ${shell(token)}`, name && `--name ${shell(name)}`, containers && "--docker"].filter(Boolean).join(" ");
      return `curl -fsSL ${shell(`${hub}/install.sh`)} | sudo sh -s -- ${args}`;
    }
    case "docker": {
      const socket = containers ? ` -v ${SOCKET}:${SOCKET} --group-add "$(stat -c %g ${SOCKET})"` : "";
      return [
        `docker rm -f ${CONTAINER} 2>/dev/null; docker run -d --pull always --restart unless-stopped --network host`,
        `--name ${CONTAINER} -v ${CONTAINER}:/data${socket} ${IMAGE}`,
        `--api ${shell(hub)} --token ${shell(token)} --name ${name ? shell(name) : '"$(hostname)"'}`
      ].join(" ");
    }
    case "compose":
      return [
        "services:",
        `  ${CONTAINER}:`,
        `    image: ${IMAGE}`,
        `    container_name: ${CONTAINER}`,
        "    pull_policy: always",
        "    restart: unless-stopped",
        "    network_mode: host",
        `    command: [${["--api", hub, ...(name ? ["--name", name] : [])].map(yaml).join(", ")}]`,
        "    environment:",
        `      PORTLYN_ENROLLMENT_TOKEN: ${yaml(token)}`,
        "    volumes:",
        `      - ${CONTAINER}:/data`,
        "volumes:",
        `  ${CONTAINER}:`
      ].join("\n");
    case "windows":
      return `& ([scriptblock]::Create((irm ${powerShell(`${hub}/install.ps1`)}))) -Token ${powerShell(token)}${name ? ` -Name ${powerShell(name)}` : ""}`;
  }
}

export type UninstallMethod = Exclude<InstallMethod, "compose">;

export const uninstallMethods = installMethods.filter((method): method is { value: UninstallMethod; label: string } => method.value !== "compose");

export function uninstallCommand(method: UninstallMethod, hub: string) {
  switch (method) {
    case "script":
      return `curl -fsSL ${shell(`${hub}/install.sh`)} | sudo sh -s -- --uninstall`;
    case "docker":
      return `docker rm -f ${CONTAINER}; docker volume rm ${CONTAINER}`;
    case "windows":
      return `& ([scriptblock]::Create((irm ${powerShell(`${hub}/install.ps1`)}))) -Uninstall`;
  }
}

/** Nodes before 1.8 do not say what they run on. */
export function uninstallMethodOf(platform?: string): UninstallMethod | null {
  if (platform === "docker" || platform === "windows") return platform;
  return platform ? "script" : null;
}
