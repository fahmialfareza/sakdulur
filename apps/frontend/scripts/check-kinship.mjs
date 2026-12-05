// Checks src/lib/kinship.ts on a fixture family: every relation type, labelled in en, id and es with the real
// messages. Run in CI (pnpm --filter frontend check-kinship). No test runner needed: Node strips the TypeScript.
import { register } from "node:module";
import { readFileSync } from "node:fs";

// The app's imports have no ".ts" extension (Next resolves them); add it for Node.
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      try { return await next(s, c); } catch (e) {
        if (s.startsWith(".") && !s.endsWith(".ts")) return next(s + ".ts", c);
        throw e;
      }
    }`),
);
const { kinshipFrom, kinshipMessage, kinGroup } = await import("../src/lib/kinship.ts");
const { createTranslator } = await import("next-intl");

// Fixture: four generations on the father's side, a second marriage, in-laws and co-parents-in-law.
//
//   Gg(m)=Gg2(f)                       Gg = great-grandparents
//        |
//   Gpa(m)=Gma(f)      Uncle2(m)       Uncle2 = grandfather's brother (great-uncle), child Gu2Kid, grandchild Cous2
//        |
//   Dad(m)=Mom(f)   Aunt(f)=AuntH(m)   Aunt's son Cous1 (first cousin); Cous1's daughter Cous1Kid
//   Dad(m)=Step(f)  (Dad's second wife, Step's son StepKid from before)
//        |
//   Ego(f)=Hus(m)  Bro(m)=BroW(f)  Half(m, Dad+Step)
//   Hus's parents HusDad, HusMom; Hus's grandfather HusGpa; Hus's sister HusSis; Hus's brother HusBro=HusBroW(f)
//        |
//   Kid(m)=KidW(f)   KidW's parents Besan1, Besan2;  Kid's son GKid; Bro's son Nephew
const people = {
  Gg: "male", Gg2: "female", Gpa: "male", Gma: "female", Uncle2: "male", Gu2Kid: "male", Cous2: "female",
  Dad: "male", Mom: "female", Aunt: "female", AuntH: "male", Cous1: "male", Cous1Kid: "female", Lik: "male", Bul: "female",
  Step: "female", StepKid: "male", Ego: "female", Hus: "male", Bro: "male", BroW: "female", Half: "male",
  HusDad: "male", HusMom: "female", HusSis: "female", HusGpa: "male", HusBro: "male", HusBroW: "female", Kid: "male", KidW: "female", Besan1: "male", Besan2: "female",
  GKid: "female", Nephew: "male",
};
const pc = (parent, child, kind, order) => ({ parent, child, ...(kind ? { kind } : {}), ...(order ? { order } : {}) });
// Ages for pakdhe/budhe (older than Dad) and paklik/bulik (younger): Aunt and Lik by birth date, Bul by birth order only.
const born = { Dad: "1955-01-01", Aunt: "1950-01-01", Lik: "1960-01-01" };
const graph = {
  tree: { _id: "t", name: "T", role: "owner", branchScoped: false },
  people: Object.entries(people).map(([id, gender]) => ({ _id: id, name: id, gender, status: "alive", canEdit: true, ...(born[id] ? { birthDate: born[id] } : {}) })),
  unions: [
    ["Gg", "Gg2"], ["Gpa", "Gma"], ["Dad", "Mom", "divorced"], ["Dad", "Step"], ["Aunt", "AuntH"], ["Ego", "Hus"],
    ["Bro", "BroW"], ["HusDad", "HusMom"], ["HusBro", "HusBroW"], ["Kid", "KidW"], ["Besan1", "Besan2"],
  ].map(([a, b, status], i) => ({ _id: `u${i}`, partners: [a, b], ...(status ? { status } : {}) })),
  parentChild: [
    pc("Gg", "Gpa"), pc("Gg2", "Gpa"), pc("Gg", "Uncle2"), pc("Gg2", "Uncle2"), pc("Uncle2", "Gu2Kid"), pc("Gu2Kid", "Cous2"),
    pc("Gpa", "Dad", undefined, 2), pc("Gma", "Dad"), pc("Gpa", "Lik"), pc("Gma", "Lik"), pc("Gpa", "Bul", undefined, 3), pc("Gma", "Bul"), pc("Gpa", "Aunt"), pc("Gma", "Aunt"), pc("Aunt", "Cous1"), pc("AuntH", "Cous1"),
    pc("Cous1", "Cous1Kid"), pc("Dad", "Ego"), pc("Mom", "Ego"), pc("Dad", "Bro"), pc("Mom", "Bro"), pc("Dad", "Half"),
    pc("Step", "Half"), pc("Step", "StepKid"), pc("HusDad", "Hus"), pc("HusMom", "Hus"), pc("HusDad", "HusSis"), pc("HusGpa", "HusDad"), pc("HusDad", "HusBro"), pc("HusMom", "HusBro"),
    pc("HusMom", "HusSis"), pc("Ego", "Kid"), pc("Hus", "Kid"), pc("Kid", "GKid"), pc("KidW", "GKid"),
    pc("Besan1", "KidW"), pc("Besan2", "KidW"), pc("Bro", "Nephew"), pc("BroW", "Nephew"),
  ],
};

// How each person is related to Ego, in en / id / es.
const expected = {
  Dad: ["Father", "Ayah", "Padre"],
  Mom: ["Mother", "Ibu", "Madre"],
  Step: ["Stepmother", "Ibu tiri", "Madrastra"],
  Gpa: ["Grandfather", "Kakek (mbah kakung)", "Abuelo"],
  Gg2: ["Great-grandmother", "Buyut", "Bisabuela"],
  Hus: ["Husband", "Suami", "Esposo"],
  Bro: ["Brother", "Saudara kandung", "Hermano"],
  Half: ["Half-brother", "Saudara seayah", "Medio hermano"],
  StepKid: ["Stepbrother", "Saudara tiri", "Hermanastro"],
  Aunt: ["Aunt", "Budhe", "Tía"], // Dad's older sister
  AuntH: ["Uncle (by marriage)", "Pakdhe", "Tío político"], // her husband takes her title
  Lik: ["Uncle", "Paklik", "Tío"], // Dad's younger brother, by birth date
  Bul: ["Aunt", "Bulik", "Tía"], // Dad's younger sister, by birth order only
  Uncle2: ["Great-uncle", "Kakek (saudara kakek/nenek)", "Tío abuelo"],
  Cous1: ["First cousin", "Sepupu", "Primo hermano"],
  Cous1Kid: ["First cousin once removed", "Keponakan (anak sepupu)", "Sobrina segunda"], // a cousin's child
  Gu2Kid: ["First cousin once removed", "Paman (sepupu orang tua)", "Tío segundo"], // a parent's cousin
  Cous2: ["Second cousin", "Sepupu dua kali (mindhoan)", "Prima segunda"],
  Nephew: ["Nephew", "Keponakan", "Sobrino"],
  BroW: ["Sister-in-law", "Ipar", "Cuñada"],
  HusDad: ["Father-in-law", "Bapak mertua", "Suegro"],
  HusSis: ["Sister-in-law", "Ipar", "Cuñada"],
  HusGpa: ["Grandfather-in-law", "Kakek mertua", "Abuelo político"], // a spouse's grandparent
  HusBroW: ["Co-sister-in-law", "Biras", "Concuñada"], // the wife of a spouse's brother
  Kid: ["Son", "Anak", "Hijo"],
  KidW: ["Daughter-in-law", "Menantu", "Nuera"],
  GKid: ["Granddaughter", "Cucu", "Nieta"],
  Besan1: ["Co-parent-in-law", "Besan", "Consuegro"],
};

const t = Object.fromEntries(
  ["en", "id", "es"].map((locale) => [
    locale,
    createTranslator({ locale, messages: JSON.parse(readFileSync(new URL(`../messages/${locale}.json`, import.meta.url))), namespace: "kinship" }),
  ]),
);
const kin = kinshipFrom(graph, "Ego");
const byId = Object.fromEntries(graph.people.map((p) => [p._id, p]));
let failed = 0;
for (const [id, want] of Object.entries(expected)) {
  const k = kin.get(id);
  if (!k) {
    failed++;
    console.error(`${id}: not related`);
    continue;
  }
  const { key, values } = kinshipMessage(k, byId[id]);
  ["en", "id", "es"].forEach((locale, i) => {
    const got = t[locale](key, values);
    if (got !== want[i]) {
      failed++;
      console.error(`${id} (${locale}): got "${got}", want "${want[i]}"`);
    }
  });
}
// Seen from someone other than Ego: [from, to, en / id / es].
const fromOthers = [
  ["GKid", "Cous1", ["First cousin twice removed", "Kakek (sepupu kakek/nenek)", "Tío abuelo segundo"]], // a grandparent's cousin
  ["Cous1", "GKid", ["First cousin twice removed", "Cucu (cucu sepupu)", "Sobrina nieta segunda"]], // a cousin's grandchild
];
for (const [from, to, want] of fromOthers) {
  const k = kinshipFrom(graph, from).get(to);
  if (!k) {
    failed++;
    console.error(`${from} → ${to}: not related`);
    continue;
  }
  const { key, values } = kinshipMessage(k, byId[to]);
  ["en", "id", "es"].forEach((locale, i) => {
    const got = t[locale](key, values);
    if (got !== want[i]) {
      failed++;
      console.error(`${from} → ${to} (${locale}): got "${got}", want "${want[i]}"`);
    }
  });
}
// Sanity: groups, the reverse direction, and nobody outside the family.
const check = (ok, msg) => ok || (failed++, console.error(msg));
check(kinGroup(kin.get("Gpa")) === "ancestors" && kinGroup(kin.get("AuntH")) === "marriage" && kinGroup(kin.get("Cous2")) === "siblings" && kinGroup(kin.get("HusGpa")) === "marriage" && kinGroup(kin.get("HusBroW")) === "marriage", "groups");
check(kinshipFrom(graph, "Nephew").get("Ego")?.type === "uncle", "Ego is Nephew's aunt");
check(kinshipFrom(graph, "Cous2").get("Ego")?.type === "cousin", "cousins both ways");
check(!kin.has("Ego"), "ego is not its own relative");
check(kinshipFrom(undefined, "Ego").size === 0 && kinshipFrom(graph, "nobody").size === 0, "empty input");
if (failed) {
  console.error(`check-kinship: ${failed} failures`);
  process.exit(1);
}
console.log(`kinship: ${Object.keys(expected).length} relations correct in en, id and es`);
