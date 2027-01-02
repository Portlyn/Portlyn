import { describe, expect, it } from "vitest";

import { dayOf, endOf, endOfNight, endText, endVisitText, guestsText, peopleOf, type SharedLink, usesText, type Visit, visitorName, visitorPlace } from "./sharing";

const at = (text: string) => new Date(`${text}:00`);

describe("the end of a link", () => {
  it.each([
    ["2026-12-31T19:30", "2027-01-01T04:00"],
    ["2026-12-31T23:59", "2027-01-01T04:00"],
    ["2027-01-01T01:00", "2027-01-01T04:00"],
    ["2027-01-01T03:30", "2027-01-02T04:00"],
    ["2027-01-01T04:00", "2027-01-02T04:00"]
  ])("tonight at %s is %s", (now, end) => {
    expect(endOfNight(at(now))).toEqual(at(end));
  });

  it("counts days on the calendar", () => {
    const now = at("2026-12-31T19:30");
    expect(endOf({ end: "day", date: "" }, now)).toEqual(at("2027-01-01T19:30"));
    expect(endOf({ end: "week", date: "" }, now)).toEqual(at("2027-01-07T19:30"));
    expect(endOf({ end: "never", date: "" }, now)).toBeNull();
  });

  it("includes the chosen day and refuses days that are over", () => {
    const now = at("2026-12-31T19:30");
    expect(endOf({ end: "date", date: "2026-12-31" }, now)).toEqual(at("2027-01-01T00:00"));
    expect(endOf({ end: "date", date: "2026-12-30" }, now)).toBeUndefined();
    expect(endOf({ end: "date", date: "" }, now)).toBeUndefined();
    expect(dayOf(now)).toBe("2026-12-31");
  });
});

it("reads the number of people", () => {
  expect(peopleOf({ people: "one", count: "9" })).toBe(1);
  expect(peopleOf({ people: "any", count: "9" })).toBe(0);
  expect(peopleOf({ people: "several", count: "9" })).toBe(9);
  for (const count of ["", "0", "-1", "1.5", "1001", "x"]) {
    expect(peopleOf({ people: "several", count })).toBeUndefined();
  }
});

const link: SharedLink = { id: 4, name: "Party", max_uses: 2, uses: 1, expires_at: null, last_used_at: null };
const visit: Visit = {
  id: "a",
  method: "link",
  link_id: 4,
  source_id: null,
  source_name: "",
  email: "",
  remote_addr: "203.0.113.5",
  user_agent: "Mozilla/5.0 (iPhone) Safari/604.1",
  country: "",
  first_seen_at: "",
  last_seen_at: "",
  own: false
};

it("says how often a link was used and when it ends", () => {
  expect(usesText(link)).toBe("1 of 2");
  expect(usesText({ uses: 7, max_uses: 0 })).toBe("7");
  expect(endText(link)).toBe("No end");
  expect(endText({ expires_at: new Date(Date.now() + 5 * 3_600_000).toISOString() })).toBe("Ends in 5 hours");
  expect(guestsText(1)).toBe("1 visitor loses access right away.");
  expect(guestsText(2)).toBe("2 visitors lose access right away.");
});

it("names visitors", () => {
  expect(visitorName(visit, [link])).toBe("Party");
  expect(visitorName(visit, [{ ...link, name: "" }])).toBe("Shared link");
  expect(visitorName({ ...visit, method: "pin" }, [])).toBe("Guest");
  expect(visitorName({ ...visit, method: "account", email: "lena@example.com" }, [])).toBe("lena@example.com");
  expect(visitorName({ ...visit, method: "account", email: "lena@example.com", own: true }, [])).toBe("lena@example.com (you)");
  expect(visitorPlace(visit)).toBe("Safari on iPhone, 203.0.113.5");
  expect(visitorPlace({ ...visit, country: "DE" })).toBe("Safari on iPhone, 203.0.113.5, Germany");
});

it("tells whether a visitor can come back", () => {
  expect(endVisitText(visit, [link])).toBe("The link still works.");
  expect(endVisitText(visit, [{ ...link, uses: 2 }])).toBe("The link is used up.");
  expect(endVisitText({ ...visit, method: "pin" }, [])).toBe("The PIN still works.");
  expect(endVisitText({ ...visit, method: "account", email: "lena@example.com" }, [])).toContain("on all services");
});
