import { readFileSync, readdirSync } from "node:fs";
import { expect, test } from "vitest";

const read = (p: string) => readFileSync(new URL(p, import.meta.url), "utf8");
const screens = readdirSync(new URL("..", import.meta.url), { recursive: true, encoding: "utf8" }).filter((f) => /\.tsx?$/.test(f) && !f.includes(".test.")).map((f) => read(`../${f}`)).join("\n");
const names = (html: string) => [...html.matchAll(/<kbd>(.+?)<\/kbd>/g)].map((m) => m[1]);

test("the guide for testers names only buttons and headings that the app has", () => {
  const named = names(read("../../../docs/uat/howto.html"));
  expect(named.length).toBeGreaterThan(50); expect([...new Set(named)].filter((n) => !screens.includes(n))).toEqual([]);
});
