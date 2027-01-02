import { createServer, type IncomingHttpHeaders, type Server } from "node:http";
import type { AddressInfo } from "node:net";

export type SeenRequest = { method: string; url: string; headers: IncomingHttpHeaders };

export type FakeApp = {
  name: string;
  port: number;
  url: string;
  /** Requests of visitors, without the health checks of the hub. */
  seen: SeenRequest[];
  stop: () => Promise<void>;
  start: () => Promise<void>;
};

/** An app behind the proxy. Its page shows its name and the request that reached it. */
export async function startApp(name: string): Promise<FakeApp> {
  let server: Server | null = null;
  const app: FakeApp = {
    name,
    port: 0,
    url: "",
    seen: [],
    start: async () => {
      const seen = app.seen;
      const next = createServer((request, response) => {
        const { method = "", url = "", headers } = request;
        if (!headers["user-agent"]?.startsWith("Go-http-client") && !headers["user-agent"]?.startsWith("Portlyn")) {
          seen.push({ method, url, headers });
        }
        response.setHeader("Content-Type", "text/html; charset=utf-8");
        response.setHeader("Cache-Control", "no-store");
        const text = JSON.stringify([name, `${method} ${url}`]).replace(/</g, "\\u003c");
        response.end(`<!doctype html><title>app</title><link rel="icon" href="data:,"><h1></h1><p></p><script>
          const [name, request] = ${text};
          document.querySelector("h1").textContent = name;
          document.querySelector("p").textContent = request;
        </script>`);
      });
      await new Promise<void>((resolve, reject) => next.once("error", reject).listen(app.port, "127.0.0.1", resolve));
      server = next;
      app.port = (next.address() as AddressInfo).port;
      app.url = `http://127.0.0.1:${app.port}`;
    },
    stop: async () => {
      const running = server;
      server = null;
      if (!running) return;
      running.closeAllConnections();
      await new Promise((resolve) => running.close(resolve));
    }
  };
  await app.start();
  return app;
}
