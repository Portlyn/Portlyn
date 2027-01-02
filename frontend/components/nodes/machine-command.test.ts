import { describe, expect, it } from "vitest";

import { hubAddress, installCommand, uninstallCommand, uninstallMethodOf } from "@/components/nodes/machine-command";

const HUB = "https://hub.example";

describe("installCommand", () => {
  it("quotes the values for the shell in use", () => {
    expect(installCommand("script", HUB, "ABC", "it's home")).toBe(
      `curl -fsSL 'https://hub.example/install.sh' | sudo sh -s -- --token 'ABC' --name 'it'"'"'s home'`
    );
    expect(installCommand("windows", HUB, "ABC", "it's home")).toBe(
      "& ([scriptblock]::Create((irm 'https://hub.example/install.ps1'))) -Token 'ABC' -Name 'it''s home'"
    );
    expect(installCommand("compose", HUB, "ABC", 'my "big" $server')).toContain(
      `command: ["--api", "https://hub.example", "--name", "my \\"big\\" $$server"]`
    );
  });

  it("falls back to the hostname", () => {
    expect(installCommand("script", HUB, "ABC")).not.toContain("--name");
    expect(installCommand("windows", HUB, "ABC")).not.toContain("-Name");
    expect(installCommand("compose", HUB, "ABC")).not.toContain("--name");
    expect(installCommand("docker", HUB, "ABC")).toContain('--name "$(hostname)"');
  });

  it("puts containers into the network of the machine and replaces an old one", () => {
    expect(installCommand("compose", HUB, "ABC")).toContain("network_mode: host");
    const docker = installCommand("docker", HUB, "ABC", "home");
    expect(docker).toContain("--network host");
    expect(docker.startsWith("docker rm -f portlyn-nodeagent 2>/dev/null;")).toBe(true);
  });
});

describe("containers", () => {
  it("hands Docker over only when asked to", () => {
    expect(installCommand("script", HUB, "ABC")).not.toContain("--docker");
    expect(installCommand("docker", HUB, "ABC")).not.toContain("docker.sock");
    expect(installCommand("script", HUB, "ABC", undefined, true)).toContain("--docker");
    expect(installCommand("docker", HUB, "ABC", undefined, true)).toContain("-v /var/run/docker.sock:/var/run/docker.sock");
  });
});

describe("uninstallCommand", () => {
  it("fits the platform of the node", () => {
    expect(uninstallCommand("script", HUB)).toBe("curl -fsSL 'https://hub.example/install.sh' | sudo sh -s -- --uninstall");
    expect(uninstallMethodOf("darwin")).toBe("script");
    expect(uninstallMethodOf("docker")).toBe("docker");
    expect(uninstallMethodOf("")).toBeNull();
  });
});

describe("hubAddress", () => {
  const setup = (base: string) => `curl -fsSL ${base}/install.sh | sudo sh -s -- --token ABC`;

  it("never sends other machines to localhost if there is a better address", () => {
    expect(hubAddress("https://portlyn.example.com", setup("http://localhost"), "vpn.example.com")).toBe("https://portlyn.example.com");
    expect(hubAddress("http://localhost:8080", setup("https://portlyn.example.com"), "vpn.example.com")).toBe("https://portlyn.example.com");
    expect(hubAddress("http://localhost:8080", setup("http://localhost"), "203.0.113.9:51820")).toBe("http://203.0.113.9:8080");
    expect(hubAddress("http://127.0.0.1:8080", setup("http://localhost"), undefined)).toBe("http://127.0.0.1:8080");
  });
});
