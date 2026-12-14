// Kinship: how each person in a tree is related to one person (ego), worked out from the tree graph already on the
// client. Labels live in messages under "kinship" (kinshipMessage turns a Kin into a key and its parameters).
//
// - Direct relatives come from relativesOf (relatives.ts), so parents, children, partners and siblings keep their
//   kinds (step, foster, half…) exactly as in the Relatives tab.
// - Blood relatives further away come from the nearest common ancestor over birth and adoptive links: (up, down)
//   steps from ego and from the other person give grandparents, uncles, cousins (degree and removal) and so on.
//   Step, foster, guardian and milk links stay direct-only, so no distant kin is invented through them.
// - By marriage: ego's partners' relatives, ego's relatives' partners, co-parents-in-law (besan) and the partners of
//   ego's partners' siblings (concuñados, biras), one marriage away at most. Anyone further is left out rather than mislabelled.
import type { Graph, GraphPerson, ParentKind, PartnerStatus } from "./api/types";
import { compareBirthDates, relativesOf, type SiblingKind } from "./relatives";

export type Kin =
  | { type: "parent"; kind: ParentKind }
  | { type: "ancestor"; gen: number; byMarriage?: boolean } // 2 = grandparent; byMarriage: a partner's grandparent
  | { type: "child"; kind: ParentKind }
  | { type: "descendant"; gen: number } // 2 = grandchild
  | { type: "sibling"; kind: SiblingKind; older?: boolean; side?: "father" | "mother" }
  // 1 = uncle/aunt, 2 = great-uncle. elder (gen 1): older than the parent they are a sibling of, which decides
  // Javanese pakdhe/budhe (older) or paklik/bulik (younger); their spouses take the same title.
  | { type: "uncle"; gen: number; elder?: boolean; byMarriage?: boolean }
  | { type: "nephew"; gen: number; byMarriage?: boolean } // 1 = nephew/niece, 2 = grandnephew
  | { type: "cousin"; degree: number; removed: number; elder?: boolean; byMarriage?: boolean } // elder: an older generation than ego
  | { type: "spouse"; status: PartnerStatus | "widowed" }
  // coSiblingInLaw (concuñado, biras): the partner of a partner's sibling.
  | { type: "parentInLaw" | "siblingInLaw" | "coSiblingInLaw" | "childInLaw" | "grandchildInLaw" | "coParentInLaw" | "relativeByMarriage" };

export type KinGroup = "ancestors" | "descendants" | "siblings" | "uncles" | "nephews" | "marriage";
export const KIN_GROUPS: KinGroup[] = ["ancestors", "descendants", "siblings", "uncles", "nephews", "marriage"];

const BLOOD: ParentKind[] = ["birth", "adopted"];

/** How every related person is related to ego: person id -> Kin (ego itself is not included). */
export function kinshipFrom(graph: Graph | undefined, egoId: string): Map<string, Kin> {
  const out = new Map<string, Kin>();
  if (!graph || !graph.people.some((p) => p._id === egoId)) return out;
  const byId = new Map(graph.people.map((p) => [p._id, p]));
  const bloodParents = new Map<string, string[]>();
  for (const pc of graph.parentChild) {
    if (!BLOOD.includes(pc.kind ?? "birth") || !byId.has(pc.parent)) continue;
    bloodParents.set(pc.child, [...(bloodParents.get(pc.child) ?? []), pc.parent]);
  }
  // A child's position set by hand among their parent's children ("anak ke-"), for age order without birth dates.
  const childOrder = new Map(graph.parentChild.filter((pc) => pc.order && pc.order > 0).map((pc) => [`${pc.parent}>${pc.child}`, pc.order!]));
  /** Whether a is older than b, two children of the same parent: birth dates first, then their order; else unknown. */
  const olderThan = (a: string, b: string, parent: string): boolean | undefined => {
    const pa = byId.get(a);
    const pb = byId.get(b);
    const byDate = pa && pb ? compareBirthDates(pa, pb) : undefined;
    if (byDate) return byDate < 0;
    const oa = childOrder.get(`${parent}>${a}`);
    const ob = childOrder.get(`${parent}>${b}`);
    return oa && ob && oa !== ob ? oa < ob : undefined;
  };
  const partnersOf = (x: string) =>
    graph.unions.filter((u) => u.partners.includes(x)).map((u) => ({ id: u.partners[0] === x ? u.partners[1] : u.partners[0], union: u }));
  const set = (id: string, kin: Kin) => {
    if (id !== egoId && byId.has(id) && !out.has(id)) out.set(id, kin);
  };

  // 1. Direct relatives, with their kinds.
  const direct = relativesOf(graph, egoId);
  const ego = byId.get(egoId)!;
  for (const l of direct.partnerLinks) set(l.person._id, { type: "spouse", status: l.widowed ? "widowed" : (l.union.status ?? "married") });
  for (const l of direct.parentLinks) set(l.person._id, { type: "parent", kind: l.kind });
  for (const l of direct.childLinks) set(l.person._id, { type: "child", kind: l.kind });
  const myBloodParents = new Set(bloodParents.get(egoId) ?? []);
  for (const l of direct.siblingLinks) {
    const order = compareBirthDates(l.person, ego);
    const kin: Kin = { type: "sibling", kind: l.kind, ...(order === undefined ? {} : { older: order < 0 }) };
    if (l.kind === "half") {
      const shared = (bloodParents.get(l.person._id) ?? []).find((p) => myBloodParents.has(p));
      const g = shared ? byId.get(shared)?.gender : undefined;
      if (g === "male") kin.side = "father";
      if (g === "female") kin.side = "mother";
    }
    set(l.person._id, kin);
  }

  // 2. Blood relatives through the nearest common ancestor.
  const ancestorCache = new Map<string, Map<string, number>>();
  const ancestors = (x: string) => {
    let a = ancestorCache.get(x);
    if (a) return a;
    a = new Map([[x, 0]]);
    let frontier = [x];
    for (let d = 1; frontier.length && d <= 30; d++) {
      const next: string[] = [];
      for (const y of frontier) {
        for (const p of bloodParents.get(y) ?? []) {
          if (a.has(p)) continue;
          a.set(p, d);
          next.push(p);
        }
      }
      frontier = next;
    }
    ancestorCache.set(x, a);
    return a;
  };
  const bloodKin = (from: string, to: string): Kin | undefined => {
    const a = ancestors(from);
    const b = ancestors(to);
    let best: [number, number] | undefined;
    let common = "";
    for (const [c, up] of a) {
      const down = b.get(c);
      if (down === undefined) continue;
      if (!best || up + down < best[0] + best[1] || (up + down === best[0] + best[1] && Math.max(up, down) < Math.max(...best))) {
        best = [up, down];
        common = c;
      }
    }
    if (!best) return undefined;
    const [up, down] = best;
    if (up === 2 && down === 1) {
      // Uncle or aunt: compare with the parent of `from` who is their sibling (a child of the common ancestor).
      const parent = (bloodParents.get(from) ?? []).find((p) => (bloodParents.get(p) ?? []).includes(common));
      const elder = parent ? olderThan(to, parent, common) : undefined;
      return { type: "uncle", gen: 1, ...(elder === undefined ? {} : { elder }) };
    }
    if (down === 0) return up === 1 ? { type: "parent", kind: "birth" } : { type: "ancestor", gen: up };
    if (up === 0) return down === 1 ? { type: "child", kind: "birth" } : { type: "descendant", gen: down };
    if (up === 1 && down === 1) return { type: "sibling", kind: "full" };
    if (down === 1) return { type: "uncle", gen: up - 1 };
    if (up === 1) return { type: "nephew", gen: down - 1 };
    return { type: "cousin", degree: Math.min(up, down) - 1, removed: Math.abs(up - down), ...(up !== down ? { elder: down < up } : {}) };
  };
  for (const p of graph.people) {
    if (p._id === egoId || out.has(p._id)) continue;
    const kin = bloodKin(egoId, p._id);
    if (kin) set(p._id, kin);
  }
  const bloodOfEgo = [...out.entries()].filter(([, k]) => isBlood(k));

  // 3. Partners' relatives (in-laws, stepchildren, relatives by marriage).
  for (const { id: s } of partnersOf(egoId)) {
    for (const p of graph.people) {
      if (p._id === egoId || out.has(p._id)) continue;
      const k = bloodKin(s, p._id);
      if (!k) continue;
      if (k.type === "parent") set(p._id, { type: "parentInLaw" });
      else if (k.type === "sibling") set(p._id, { type: "siblingInLaw" });
      else if (k.type === "child") set(p._id, { type: "child", kind: "step" });
      else if (k.type === "ancestor" || k.type === "uncle" || k.type === "nephew" || k.type === "cousin") set(p._id, { ...k, byMarriage: true });
      else set(p._id, { type: "relativeByMarriage" });
    }
  }

  // 4. Blood relatives' partners.
  for (const [r, k] of bloodOfEgo) {
    for (const { id: q } of partnersOf(r)) {
      if (q === egoId || out.has(q)) continue;
      if (k.type === "child") set(q, { type: "childInLaw" });
      else if (k.type === "descendant" && k.gen === 2) set(q, { type: "grandchildInLaw" });
      else if (k.type === "sibling") set(q, { type: "siblingInLaw" });
      else if (k.type === "parent") set(q, { type: "parent", kind: "step" });
      else if (k.type === "uncle" || k.type === "nephew" || k.type === "cousin") set(q, { ...k, byMarriage: true });
      else set(q, { type: "relativeByMarriage" });
    }
  }

  // 5. Co-parents-in-law (besan, consuegros): the parents of a child's partner.
  for (const [c, k] of bloodOfEgo) {
    if (k.type !== "child") continue;
    for (const { id: q } of partnersOf(c)) for (const p of bloodParents.get(q) ?? []) set(p, { type: "coParentInLaw" });
  }

  // 6. Co-siblings-in-law (concuñados, biras): the partners of a partner's siblings.
  for (const { id: s } of partnersOf(egoId)) {
    for (const p of graph.people) {
      if (p._id === s || bloodKin(s, p._id)?.type !== "sibling") continue;
      for (const { id: q } of partnersOf(p._id)) set(q, { type: "coSiblingInLaw" });
    }
  }
  return out;
}

function isBlood(k: Kin) {
  return (
    ((k.type === "parent" || k.type === "child") && BLOOD.includes(k.kind)) ||
    (k.type === "sibling" && (k.kind === "full" || k.kind === "half" || k.kind === "adopted")) ||
    ((k.type === "ancestor" || k.type === "uncle" || k.type === "nephew" || k.type === "cousin") && !k.byMarriage) ||
    k.type === "descendant"
  );
}

// Languages whose labels (messages: kinship.rel.cousin) name a first cousin one or two generations away as an
// uncle/aunt or nephew/niece: Spanish tío segundo / sobrino segundo, Indonesian paman / keponakan (sepupu orang tua).
const COUSIN_AS_UNCLE_LOCALES = new Set(["es", "id"]);

/** The Kinship tab's group for a relative; the locale matters where a language's label puts them in another generation. */
export function kinGroup(k: Kin, locale = "en"): KinGroup {
  if (k.type === "cousin" && !k.byMarriage && k.degree === 1 && k.removed >= 1 && k.removed <= 2 && COUSIN_AS_UNCLE_LOCALES.has(locale)) {
    return k.elder ? "uncles" : "nephews";
  }
  switch (k.type) {
    case "parent":
      return "ancestors";
    case "ancestor":
      return k.byMarriage ? "marriage" : "ancestors";
    case "child":
    case "descendant":
      return "descendants";
    case "sibling":
    case "cousin":
      return k.type === "cousin" && k.byMarriage ? "marriage" : "siblings";
    case "uncle":
      return k.byMarriage ? "marriage" : "uncles";
    case "nephew":
      return k.byMarriage ? "marriage" : "nephews";
    default:
      return "marriage";
  }
}

/** Smaller = closer, for sorting within a group. */
export function kinCloseness(k: Kin): number {
  switch (k.type) {
    case "spouse":
      return 0;
    case "parent":
    case "child":
      return 1;
    case "ancestor":
    case "descendant":
      return k.gen;
    case "sibling":
      return 2;
    case "uncle":
    case "nephew":
      return 2 + k.gen;
    case "cousin":
      return 3 + k.degree * 2 + k.removed;
    case "parentInLaw":
    case "childInLaw":
      return 2;
    case "siblingInLaw":
      return 3;
    case "grandchildInLaw":
    case "coParentInLaw":
    case "coSiblingInLaw":
      return 4;
    default:
      return 10;
  }
}

/** The message key under "kinship" and its parameters (every parameter is always set: ICU needs them all). */
export function kinshipMessage(k: Kin, person: Pick<GraphPerson, "gender">): { key: string; values: Record<string, string | number> } {
  const values: Record<string, string | number> = {
    gender: person.gender === "male" || person.gender === "female" ? person.gender : "other",
    kind: "birth",
    gen: "1",
    greats: 0,
    degree: "1",
    removed: 0,
    marriage: "no",
    status: "married",
    older: "unknown",
    side: "unknown",
    elder: "unknown",
  };
  switch (k.type) {
    case "parent":
    case "child":
      values.kind = k.kind;
      break;
    case "ancestor":
    case "descendant":
      values.gen = String(k.gen);
      values.greats = k.gen - 2;
      if (k.type === "ancestor") values.marriage = k.byMarriage ? "yes" : "no";
      break;
    case "sibling":
      values.kind = k.kind;
      values.older = k.older === undefined ? "unknown" : k.older ? "older" : "younger";
      values.side = k.side ?? "unknown";
      break;
    case "uncle":
    case "nephew":
      values.gen = String(k.gen);
      values.greats = k.type === "uncle" ? k.gen - 1 : k.gen - 2;
      values.marriage = k.byMarriage ? "yes" : "no";
      if (k.type === "uncle" && k.elder !== undefined) values.elder = k.elder ? "yes" : "no";
      break;
    case "cousin":
      values.degree = String(k.degree);
      values.removed = k.removed;
      values.elder = k.elder ? "yes" : "no";
      values.marriage = k.byMarriage ? "yes" : "no";
      break;
    case "spouse":
      values.status = k.status;
      break;
  }
  return { key: `rel.${k.type}`, values };
}
