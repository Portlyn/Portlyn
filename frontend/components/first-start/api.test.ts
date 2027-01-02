import { afterEach, describe, expect, it, vi } from "vitest";

import { restoreBackup, setupState, waitForHub } from "@/components/first-start/api";
import { ApiError } from "@/lib/api";

afterEach(() => vi.unstubAllGlobals());

describe("setupState", () => {
  it("tells a wrong code from a hub that is set up", () => {
    expect(setupState(new ApiError("", 403, "invalid_setup_code"))).toBe("wrong-code");
    expect(setupState(new ApiError("", 404))).toBe("done");
    expect(setupState(new ApiError("", 429, "rate_limited"))).toBeNull();
    expect(setupState(new TypeError("Failed to fetch"))).toBeNull();
  });
});

describe("waitForHub", () => {
  it("goes on once the hub answers", async () => {
    const ready = vi.fn().mockRejectedValueOnce(new TypeError()).mockRejectedValueOnce(new ApiError("", 403)).mockResolvedValue({});
    await waitForHub(ready, 0);
    expect(ready).toHaveBeenCalledTimes(3);
  });

  it("gives up at some point", async () => {
    await expect(waitForHub(() => Promise.reject(new TypeError()), 0, 3)).rejects.toThrow("did not start again");
  });
});

describe("restoreBackup", () => {
  it("sends the passphrase before the file and leaves the type to the browser", async () => {
    const fetch = vi.fn().mockResolvedValue(new Response("{}", { status: 200 }));
    vi.stubGlobal("fetch", fetch);
    await restoreBackup("CODE", new File(["x"], "hub.backup"), "correct horse");
    const init = fetch.mock.calls[0][1] as RequestInit;
    expect([...(init.body as FormData).keys()]).toEqual(["passphrase", "file"]);
    const headers = init.headers as Headers;
    expect(headers.get("X-Setup-Code")).toBe("CODE");
    expect(headers.has("Content-Type")).toBe(false);
  });
});
