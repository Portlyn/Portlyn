import { type APIRequestContext, type Browser, type BrowserContext, type BrowserContextOptions, expect, type Page, request, test as base } from "@playwright/test";

import { ADMIN_EMAIL, ADMIN_PASSWORD, liveOnly, liveReason } from "../helpers";
import { type FakeApp, startApp } from "./app";
import { type MailServer, startMailServer } from "./mail";
import { startTools, type Tools } from "./tools";

export type Service = { id: number; name: string; hostname: string };
export type Account = { id: number; email: string; password: string };
type Access = "account" | "public" | { groups?: number[]; roles?: string[]; people?: number[] };

const policy = (mode: string, { roles = [], groups = [], people = [] }: Exclude<Access, string> = {}) => ({
  access_mode: mode,
  allowed_roles: roles,
  allowed_groups: groups,
  allowed_users: people
});

/** The API as one account. */
export class Api {
  private constructor(
    readonly request: APIRequestContext,
    readonly baseURL: string
  ) {}

  static async signIn(baseURL: string, email = ADMIN_EMAIL, password = ADMIN_PASSWORD) {
    const api = new Api(await request.newContext({ baseURL, ignoreHTTPSErrors: true }), baseURL);
    await api.request.get("/api/v1/auth/config");
    await api.post("/auth/login", { email, password });
    return api;
  }

  async send(method: string, path: string, data?: unknown) {
    const { cookies } = await this.request.storageState();
    const csrf = cookies.find((cookie) => cookie.name === "portlyn_csrf")?.value ?? "";
    return this.request.fetch(`/api/v1${path}`, { method, data: data as never, headers: { "X-CSRF-Token": csrf } });
  }

  private async call<T = any>(method: string, path: string, data?: unknown): Promise<T> {
    const answer = await this.send(method, path, data);
    const text = await answer.text();
    expect(answer.ok(), `${method} ${path}: ${answer.status()} ${text}`).toBe(true);
    return (answer.headers()["content-type"]?.includes("json") ? JSON.parse(text) : text) as T;
  }

  get = <T = any>(path: string) => this.call<T>("GET", path);
  post = <T = any>(path: string, data?: unknown) => this.call<T>("POST", path, data);
  patch = <T = any>(path: string, data: unknown) => this.call<T>("PATCH", path, data);
  put = <T = any>(path: string, data?: unknown) => this.call<T>("PUT", path, data);
  /** Something that a test already removed is fine. */
  async delete(path: string) {
    const answer = await this.send("DELETE", path);
    expect(answer.ok() || answer.status() === 404, `DELETE ${path}: ${answer.status()} ${await answer.text()}`).toBe(true);
  }
}

let counter = 0;

/** Prepares what a test needs through the API and clears it away again. */
export class Lab {
  private readonly undo: Array<() => Promise<unknown>> = [];
  private domainID = 0;
  /** Names of this test, so nothing meets what another test left behind. */
  readonly tag = `t${(++counter).toString(36)}${Date.now().toString(36).slice(-5)}`;
  readonly domain = `${this.tag}.localhost`;

  constructor(
    readonly api: Api,
    private readonly browser: Browser
  ) {}

  onEnd(step: () => Promise<unknown>) {
    this.undo.push(step);
  }

  async end() {
    const results: unknown[] = [];
    for (const step of this.undo.reverse()) await step().catch((error) => results.push(error));
    expect(results).toEqual([]);
  }

  get port() {
    return Number(new URL(this.api.baseURL).port);
  }

  address = (service: { hostname: string }, path = "/") => `http://${service.hostname}:${this.port}${path}`;

  async app(name = "Wiki"): Promise<FakeApp> {
    const app = await startApp(name);
    this.onEnd(app.stop);
    return app;
  }

  async domainRecord() {
    if (!this.domainID) {
      const { id } = await this.api.post("/domains", { name: this.domain, type: "root" });
      this.domainID = id;
      this.onEnd(() => this.api.delete(`/domains/${id}`));
    }
    return this.domainID;
  }

  async service(name: string, target: string | { url: string }, access: Access = "account", more: Record<string, unknown> = {}): Promise<Service> {
    const service = await this.api.post<Service>("/services", {
      name,
      domain_id: await this.domainRecord(),
      subdomain: name.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
      path: "/",
      tls_mode: "offload",
      ...(more.targets ? {} : { target_url: typeof target === "string" ? target : target.url }),
      access_policy: typeof access === "object" ? policy("restricted", access) : policy(access === "public" ? "public" : "authenticated"),
      ...more
    });
    this.onEnd(() => this.api.delete(`/services/${service.id}`));
    return service;
  }

  /** Somebody who has already chosen a password. */
  async account(name = "viewer", role = "viewer"): Promise<Account> {
    const email = `${name}-${this.tag}@example.test`;
    const first = "FirstPassword!2026";
    const { id } = await this.api.post("/users", { email, password: first, role });
    this.onEnd(() => this.api.delete(`/users/${id}`));
    const own = await Api.signIn(this.api.baseURL, email, first);
    await own.post("/me/account-setup", { email, password: ADMIN_PASSWORD });
    await own.request.dispose();
    return { id, email, password: ADMIN_PASSWORD };
  }

  async group(name: string, ...members: Account[]): Promise<number> {
    const { id } = await this.api.post("/groups", { name: `${name} ${this.tag}`, description: "" });
    this.onEnd(() => this.api.delete(`/groups/${id}`));
    for (const member of members) await this.api.post(`/groups/${id}/members`, { user_id: member.id });
    return id;
  }

  /** A browser of its own, signed in when an account is given. */
  async visitor(account?: { email: string; password: string }, options: BrowserContextOptions & { from?: string } = {}): Promise<Page> {
    const { from, ...rest } = options;
    const context = await this.browser.newContext({ ...rest, ...(from ? { extraHTTPHeaders: { "X-Forwarded-For": from } } : {}) });
    this.onEnd(() => context.close());
    if (account) await enter(context, this.api.baseURL, account);
    return context.newPage();
  }

  /** A program that opens a service, without following anything. */
  fetch(service: { hostname: string }, path = "/", init: { method?: string; headers?: Record<string, string>; data?: string } = {}) {
    return this.api.request.fetch(`http://127.0.0.1:${this.port}${path}`, {
      ...init,
      headers: { Host: service.hostname, Accept: "application/json", ...init.headers },
      maxRedirects: 0
    });
  }
}

export async function enter(context: BrowserContext, baseURL: string, { email, password }: { email: string; password: string }) {
  const api = await Api.signIn(baseURL, email, password);
  const { cookies } = await api.request.storageState();
  await context.addCookies(cookies);
  await api.request.dispose();
}

export const test = base.extend<{ lab: Lab; admin: Page }, { api: Api; mail: MailServer; tools: Tools }>({
  api: [
    // biome-ignore lint/correctness/noEmptyPattern: Playwright reads the names of the fixtures from it
    async ({}, use) => {
      const api = await Api.signIn(process.env.PLAYWRIGHT_BASE_URL || "http://localhost:3000");
      await use(api);
      await api.request.dispose();
    },
    { scope: "worker" }
  ],
  /** Set as the email server of the hub. */
  mail: [
    async ({ api }, use) => {
      const mail = await startMailServer();
      const settings = { smtp_enabled: true, smtp_host: "127.0.0.1", smtp_port: mail.port, smtp_username: "", smtp_encryption: "none", smtp_from_email: "hub@example.test" };
      await api.patch("/settings/auth", settings);
      await use(mail);
      await api.patch("/settings/auth", { smtp_enabled: false });
      await mail.close();
    },
    { scope: "worker" }
  ],
  tools: [
    // biome-ignore lint/correctness/noEmptyPattern: Playwright reads the names of the fixtures from it
    async ({}, use) => {
      const tools = await startTools();
      await use(tools);
      tools.close();
    },
    { scope: "worker", timeout: 120_000 }
  ],
  lab: async ({ api, browser }, use) => {
    const lab = new Lab(api, browser);
    await use(lab);
    await lab.end();
  },
  /** The page of a signed in admin. */
  admin: async ({ page, baseURL }, use) => {
    await enter(page.context(), baseURL!, { email: ADMIN_EMAIL, password: ADMIN_PASSWORD });
    await use(page);
  }
});

export { expect, liveOnly, liveReason };
