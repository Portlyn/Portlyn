// @vitest-environment-options {"url": "https://home.duckdns.org/login"}
import { expect, it } from "vitest";

import { chooseLanguage } from "@/lib/language";

it("remembers the choice for the services when the parent domain is shared with strangers", async () => {
  await chooseLanguage("fr", true);
  await chooseLanguage("de", true);
  expect(window.location.hostname).toBe("home.duckdns.org");
  expect(document.cookie).toBe("portlyn_language=de");
});
