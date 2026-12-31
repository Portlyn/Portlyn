import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError, apiFetch, buildApiUrl, setApiToken, setUnauthorizedHandler } from "@/lib/api";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function lastInit(): RequestInit {
  const mock = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
  return mock.mock.calls[mock.mock.calls.length - 1][1] as RequestInit;
}

function lastHeaders(): Headers {
  return lastInit().headers as Headers;
}

describe("apiFetch", () => {
  beforeEach(() => {
    globalThis.fetch = vi.fn().mockImplementation(async () => jsonResponse({ ok: true }));
    setApiToken(null);
    setUnauthorizedHandler(null);
    document.cookie = "portlyn_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/";
  });

  afterEach(() => {
    vi.restoreAllMocks();
    setApiToken(null);
    setUnauthorizedHandler(null);
  });

  it("sends credentials and skips the cache", async () => {
    await apiFetch("/api/v1/me");
    const init = lastInit();
    expect(init.credentials).toBe("include");
    expect(init.cache).toBe("no-store");
  });

  it("attaches the bearer token once it is set", async () => {
    await apiFetch("/api/v1/me");
    expect(lastHeaders().has("Authorization")).toBe(false);

    setApiToken("token-abc");
    await apiFetch("/api/v1/me");
    expect(lastHeaders().get("Authorization")).toBe("Bearer token-abc");
  });

  it("omits the bearer token when auth is disabled", async () => {
    setApiToken("token-abc");
    await apiFetch("/api/v1/auth/config", undefined, { auth: false });
    expect(lastHeaders().has("Authorization")).toBe(false);
  });

  it("sends the CSRF token on state changing requests only", async () => {
    document.cookie = "portlyn_csrf=csrf-value; path=/";

    await apiFetch("/api/v1/me");
    expect(lastHeaders().has("X-CSRF-Token")).toBe(false);

    await apiFetch("/api/v1/me", { method: "POST", body: "{}" });
    expect(lastHeaders().get("X-CSRF-Token")).toBe("csrf-value");

    await apiFetch("/api/v1/me", { method: "delete" });
    expect(lastHeaders().get("X-CSRF-Token")).toBe("csrf-value");
  });

  it("sets a JSON content type when there is a body", async () => {
    await apiFetch("/api/v1/me", { method: "POST", body: "{}" });
    expect(lastHeaders().get("Content-Type")).toBe("application/json");
  });

  it("returns undefined for 204 responses", async () => {
    globalThis.fetch = vi.fn().mockImplementation(async () => new Response(null, { status: 204 }));
    await expect(apiFetch("/api/v1/services/1")).resolves.toBeUndefined();
  });

  it("turns error payloads into ApiError", async () => {
    globalThis.fetch = vi
      .fn()
      .mockImplementation(async () => jsonResponse({ error: { message: "nope", code: "forbidden" } }, 403));

    const error = (await apiFetch("/api/v1/services").catch((err) => err)) as ApiError;
    expect(error).toBeInstanceOf(ApiError);
    expect(error.status).toBe(403);
    expect(error.code).toBe("forbidden");
    expect(error.message).toBe("nope");
  });

  it("falls back to a status message when the body is not JSON", async () => {
    globalThis.fetch = vi.fn().mockImplementation(async () => new Response("<html>", { status: 500 }));
    const error = (await apiFetch("/api/v1/services").catch((err) => err)) as ApiError;
    expect(error.message).toBe("Request failed with status 500");
  });

  it("calls the unauthorized handler on 401", async () => {
    globalThis.fetch = vi.fn().mockImplementation(async () => jsonResponse({ error: { message: "no" } }, 401));
    const handler = vi.fn();
    setUnauthorizedHandler(handler);

    await apiFetch("/api/v1/me").catch(() => undefined);
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("leaves the unauthorized handler alone when opted out", async () => {
    globalThis.fetch = vi.fn().mockImplementation(async () => jsonResponse({ error: { message: "no" } }, 401));
    const handler = vi.fn();
    setUnauthorizedHandler(handler);

    await apiFetch("/api/v1/me", undefined, { handleUnauthorized: false }).catch(() => undefined);
    expect(handler).not.toHaveBeenCalled();
  });

  it("does not fire the unauthorized handler for other error codes", async () => {
    globalThis.fetch = vi.fn().mockImplementation(async () => jsonResponse({ error: { message: "no" } }, 403));
    const handler = vi.fn();
    setUnauthorizedHandler(handler);

    await apiFetch("/api/v1/me").catch(() => undefined);
    expect(handler).not.toHaveBeenCalled();
  });
});

describe("renewing the session", () => {
  const over = () => jsonResponse({ error: { message: "missing or invalid session", code: "unauthorized" } }, 401);
  let signedIn: boolean;
  let renewable: boolean;
  let calls: string[];

  beforeEach(() => {
    signedIn = false;
    renewable = true;
    calls = [];
    globalThis.fetch = vi.fn().mockImplementation(async (url: string) => {
      calls.push(url);
      if (url.endsWith("/auth/refresh")) {
        await new Promise((resolve) => setTimeout(resolve, 5));
        signedIn = renewable;
        return renewable ? jsonResponse({ token: "" }) : over();
      }
      return signedIn ? jsonResponse({ url }) : over();
    });
  });

  afterEach(() => setUnauthorizedHandler(null));

  const renewals = () => calls.filter((url) => url.endsWith("/auth/refresh")).length;

  it("renews once for parallel requests and repeats them", async () => {
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    const paths = ["/api/v1/me", "/api/v1/services", "/api/v1/nodes"];
    const answers = await Promise.all(paths.map((path) => apiFetch<{ url: string }>(path)));
    expect(answers.map((answer) => answer.url)).toEqual(paths);
    expect(renewals()).toBe(1);
    expect(handler).not.toHaveBeenCalled();
  });

  it("does not renew again for a refusal from before the renewal", async () => {
    let refuseLate: (response: Response) => void = () => undefined;
    const answer = globalThis.fetch;
    globalThis.fetch = vi.fn().mockImplementationOnce(() => new Promise<Response>((resolve) => {
      refuseLate = resolve;
    })).mockImplementation(answer);
    const slow = apiFetch("/api/v1/slow");
    await apiFetch("/api/v1/me");
    refuseLate(over());
    await slow;
    expect(renewals()).toBe(1);
  });

  it("asks to sign in once the session is over", async () => {
    renewable = false;
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    await expect(apiFetch("/api/v1/me")).rejects.toMatchObject({ status: 401, code: "unauthorized" });
    expect(calls).toEqual(["/api/v1/me", "/api/v1/auth/refresh"]);
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("keeps people signed in while the server does not answer", async () => {
    const answer = globalThis.fetch;
    globalThis.fetch = vi.fn().mockImplementation(async (url: string) =>
      url.endsWith("/auth/refresh") ? new Response("", { status: 502 }) : answer(url)
    );
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    await expect(apiFetch("/api/v1/me")).rejects.toMatchObject({ status: 502 });
    expect(handler).not.toHaveBeenCalled();
  });

  it("leaves wrong passwords and codes alone", async () => {
    globalThis.fetch = vi.fn().mockImplementation(async (url: string) => {
      calls.push(url);
      return jsonResponse({ error: { message: "no", code: "invalid_mfa_code" } }, 401);
    });
    await expect(apiFetch("/api/v1/me/mfa/enable", { method: "POST" }, { handleUnauthorized: false })).rejects.toThrow("no");
    expect(renewals()).toBe(0);
  });
});

describe("an expired CSRF cookie", () => {
  it("is replaced and the request repeated once", async () => {
    document.cookie = "portlyn_csrf=old; path=/";
    const seen: (string | null)[] = [];
    globalThis.fetch = vi.fn().mockImplementation(async (_url: string, init: RequestInit) => {
      const token = (init.headers as Headers).get("X-CSRF-Token");
      seen.push(token);
      if (token === "new") {
        return jsonResponse({ ok: true });
      }
      document.cookie = "portlyn_csrf=new; path=/";
      return jsonResponse({ error: { message: "csrf validation failed", code: "csrf_failed" } }, 403);
    });
    await expect(apiFetch("/api/v1/services", { method: "POST", body: "{}" })).resolves.toEqual({ ok: true });
    expect(seen).toEqual(["old", "new"]);
  });

  it("gives up when the new cookie is refused as well", async () => {
    document.cookie = "portlyn_csrf=old; path=/";
    let sent = 0;
    globalThis.fetch = vi.fn().mockImplementation(async () => {
      if (++sent > 5) {
        throw new Error("asked over and over");
      }
      document.cookie = `portlyn_csrf=new-${sent}; path=/`;
      return jsonResponse({ error: { message: "csrf validation failed", code: "csrf_failed" } }, 403);
    });
    await expect(apiFetch("/api/v1/services", { method: "POST" })).rejects.toMatchObject({ code: "csrf_failed" });
    expect(sent).toBe(2);
  });

  it("does not repeat without a new cookie", async () => {
    document.cookie = "portlyn_csrf=same; path=/";
    globalThis.fetch = vi.fn().mockImplementation(async () => jsonResponse({ error: { message: "csrf validation failed", code: "csrf_failed" } }, 403));
    await expect(apiFetch("/api/v1/services", { method: "POST" })).rejects.toMatchObject({ code: "csrf_failed" });
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);
  });
});

describe("buildApiUrl", () => {
  it("roots paths that are missing a leading slash", () => {
    expect(buildApiUrl("api/v1/me")).toBe("/api/v1/me");
    expect(buildApiUrl("/api/v1/me")).toBe("/api/v1/me");
  });
});
