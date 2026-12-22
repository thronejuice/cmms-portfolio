import { readFileSync } from "node:fs";
import { expect, it } from "vitest";
import { STATUS_LABEL, TRANSITIONS, UNOWNED, VOID } from "./workflow";

/** The API decides; this copy only hides buttons. After an agreed change, update both files. */
it("has the same workflow as the API", () => {
  const api = JSON.parse(readFileSync(new URL("../../../api/internal/domain/workflow.json", import.meta.url), "utf8"));
  const transitions = Object.fromEntries(Object.entries(TRANSITIONS).map(([from, list]) => [from, list.map((t) => ({ to: t.to, roles: t.roles, reason: !!t.reason }))]));
  expect(api).toEqual({ labels: STATUS_LABEL, void: VOID, unowned: UNOWNED, transitions });
});
