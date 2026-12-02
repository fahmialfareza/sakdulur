// Every language file in messages/ must have exactly the keys of en.json: a missing key shows its raw name in
// the interface. Run in CI (pnpm --filter frontend check-messages).
import { readdirSync, readFileSync } from "node:fs";

const dir = new URL("../messages/", import.meta.url);
const keys = (obj, prefix = "") =>
  Object.entries(obj).flatMap(([k, v]) => (v && typeof v === "object" ? keys(v, `${prefix}${k}.`) : [`${prefix}${k}`]));
const load = (file) => new Set(keys(JSON.parse(readFileSync(new URL(file, dir), "utf8"))));

const en = load("en.json");
let failed = false;
for (const file of readdirSync(dir).filter((f) => f.endsWith(".json") && f !== "en.json")) {
  const other = load(file);
  const missing = [...en].filter((k) => !other.has(k));
  const extra = [...other].filter((k) => !en.has(k));
  if (missing.length || extra.length) {
    failed = true;
    console.error(`${file}: missing ${missing.join(", ") || "none"}; extra ${extra.join(", ") || "none"}`);
  }
}
if (failed) process.exit(1);
console.log(`messages: ${en.size} keys in every language`);
