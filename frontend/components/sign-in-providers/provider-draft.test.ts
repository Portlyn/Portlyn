import { describe, expect, it } from "vitest";

import { cleanAddress, presets, splitIssuer } from "@/components/sign-in-providers/presets";
import { draftFrom, draftProblems, newDraft, payloadOf, switched, switchKind } from "@/components/sign-in-providers/provider-draft";
import type { ProviderKind, SignInProvider } from "@/lib/sign-in-providers";

const directory = "11111111-2222-3333-4444-555555555555";

describe("presets", () => {
  it("find their fields in the address they made", () => {
    for (const [name, preset] of Object.entries(presets)) {
      const kind = name as ProviderKind;
      const address = kind === "microsoft" ? directory : "https://id.example.com/sub";
      const issuer = preset.issuer(address, preset.part ? "home" : "", "portlyn");
      expect(splitIssuer(kind, issuer, "portlyn")).toEqual({ address: preset.address ? address : "", part: preset.part ? "home" : "" });
    }
  });

  it("do not force an address of another shape into the fields", () => {
    expect(splitIssuer("keycloak", "https://id.example.com")).toBeNull();
    expect(splitIssuer("authentik", "https://id.example.com/application/o/a/b/")).toBeNull();
    expect(splitIssuer("kanidm", "https://idm.example.com/oauth2/openid/other", "portlyn")).toBeNull();
  });

  it("accept an address copied from the discovery document", () => {
    expect(cleanAddress(" https://id.example.com/.well-known/openid-configuration ")).toBe("https://id.example.com");
    expect(cleanAddress("https://id.example.com//")).toBe("https://id.example.com");
  });
});

describe("the form of a provider", () => {
  const filled = { ...newDraft("keycloak"), address: "https://id.example.com/", part: "home", clientId: "portlyn", clientSecret: "secret" };

  it("puts the address together", () => {
    expect(draftProblems(filled, null, [])).toEqual({});
    expect(payloadOf(filled, true)).toMatchObject({
      name: "Keycloak",
      issuer_url: "https://id.example.com/realms/home",
      newcomers: "nobody",
      groups_claim: "realm_access.roles"
    });
  });

  it("asks only for what the preset needs", () => {
    expect(Object.keys(draftProblems(newDraft("google"), null, ["google"])).sort()).toEqual(["clientId", "clientSecret", "name"]);
    expect(Object.keys(draftProblems(newDraft("authentik"), null, []))).toContain("part");
  });

  it("asks for the organisations of GitHub only when they matter", () => {
    const github = { ...newDraft("github"), clientId: "a", clientSecret: "b" };
    expect(payloadOf(github, true).groups_claim).toBe("");
    expect(payloadOf({ ...github, admins: ["acme"] }, true).groups_claim).toBe("groups");
  });

  it("keeps a stored provider as it is", () => {
    const { client_secret: _secret, ...stored } = payloadOf({ ...filled, groups: [{ groupId: "3", values: ["family"] }], own: true }, true);
    const item = { ...stored, id: 1, client_secret_configured: true } as SignInProvider;
    expect(payloadOf(draftFrom(item), true)).toEqual(stored);
    expect(switched({ ...item, created_at: "", seen_values: {} }, false)).toEqual({ ...stored, enabled: false });
    expect(draftProblems(draftFrom(item), item, [])).toEqual({});
    expect(draftProblems({ ...draftFrom(item), part: "work" }, item, []).clientSecret).toBeTruthy();
  });

  it("takes over accounts only where addresses are checked", () => {
    const kinds = Object.keys(presets) as ProviderKind[];
    expect(kinds.filter((kind) => newDraft(kind).linkByEmail)).toEqual(["google", "github"]);
  });

  it("keeps an own name when the provider changes", () => {
    expect(switchKind(newDraft("google"), "github").name).toBe("GitHub");
    expect(switchKind({ ...newDraft("google"), name: "Family" }, "github").name).toBe("Family");
  });

  it("wants whole lines for groups", () => {
    expect(draftProblems({ ...filled, groups: [{ groupId: "3", values: [] }] }, null, []).groups).toBeTruthy();
    expect(payloadOf({ ...filled, groups: [{ groupId: null, values: [] }] }, true).group_mappings).toEqual([]);
  });
});
