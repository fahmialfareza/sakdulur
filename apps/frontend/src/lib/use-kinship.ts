"use client";

import { useLocale, useTranslations } from "next-intl";
import { useCallback, useMemo } from "react";
import type { Graph, GraphPerson } from "./api/types";
import { type Kin, kinshipFrom, kinshipMessage } from "./kinship";

/** How everyone is related to egoId, recomputed only when the graph or ego changes. */
export function useKinship(graph: Graph | undefined, egoId: string | null | undefined) {
  return useMemo(() => (egoId ? kinshipFrom(graph, egoId) : new Map<string, Kin>()), [graph, egoId]);
}

/** Labels for Kin values in the current language: "Second cousin", and "Your second cousin" for the viewer. */
export function useKinLabel() {
  const t = useTranslations("kinship");
  const locale = useLocale();
  const label = useCallback(
    (kin: Kin, person: Pick<GraphPerson, "gender">) => {
      const { key, values } = kinshipMessage(kin, person);
      return t(key, values);
    },
    [t],
  );
  // "Your {relation}" / "Tu {relation}" put the relation mid-sentence, so it loses its capital; Indonesian puts it
  // first ("{relation} Anda") and keeps it.
  const yours = useCallback(
    (kin: Kin, person: Pick<GraphPerson, "gender">) => {
      const relation = label(kin, person);
      const midSentence = !t.raw("yours").startsWith("{relation}");
      return t("yours", { relation: midSentence ? relation.charAt(0).toLocaleLowerCase(locale) + relation.slice(1) : relation });
    },
    [label, locale, t],
  );
  return { label, yours };
}
