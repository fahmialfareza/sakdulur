"use client";

import { Search } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useMemo, useState } from "react";
import { PersonAvatar } from "@/components/common/person-avatar";
import { Input } from "@/components/ui/input";
import type { Graph } from "@/lib/api/types";
import { lifeSpan } from "@/lib/format";
import { KIN_GROUPS, kinCloseness, kinGroup } from "@/lib/kinship";
import { useKinLabel, useKinship } from "@/lib/use-kinship";

// Case- and accent-insensitive, so "maria" finds "María".
const normalizeSearch = (s: string) =>
  s
    .normalize("NFD")
    .replace(/\p{Diacritic}/gu, "")
    .toLowerCase()
    .trim();

/** Everyone related to a person, grouped and labelled from that person's point of view (Kinship tab). */
export function KinshipPanel({ personId, graph, onFocus }: { personId: string; graph: Graph | undefined; onFocus: (id: string) => void }) {
  const t = useTranslations("kinship");
  const locale = useLocale();
  const { label } = useKinLabel();
  const kin = useKinship(graph, personId);
  const [query, setQuery] = useState("");
  const self = graph?.people.find((p) => p._id === personId);

  const groups = useMemo(() => {
    const people = new Map(graph?.people.map((p) => [p._id, p]));
    const q = normalizeSearch(query);
    const rows = [...kin.entries()].flatMap(([id, k]) => {
      const person = people.get(id);
      if (!person) return [];
      const text = label(k, person);
      if (q && !normalizeSearch(`${person.name} ${person.nickname ?? ""} ${text}`).includes(q)) return [];
      return [{ person, kin: k, text }];
    });
    return KIN_GROUPS.map((g) => ({
      group: g,
      rows: rows.filter((r) => kinGroup(r.kin, locale) === g).sort((a, b) => kinCloseness(a.kin) - kinCloseness(b.kin) || a.person.name.localeCompare(b.person.name)),
    })).filter((g) => g.rows.length > 0);
  }, [graph, kin, label, locale, query]);

  if (kin.size === 0) return <p className="text-sm text-muted-foreground">{t("empty", { name: self?.name ?? "" })}</p>;

  return (
    <div className="space-y-5">
      <p className="text-sm text-muted-foreground">{t("intro", { name: self?.name ?? "" })}</p>
      {kin.size > 20 ? (
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t("filter")} aria-label={t("filter")} className="pl-8" />
        </div>
      ) : null}
      {groups.map(({ group, rows }) => (
        <section key={group} aria-labelledby={`kin-${group}`}>
          <h3 id={`kin-${group}`} className="mb-2 flex items-baseline justify-between text-xs font-medium uppercase tracking-wide text-muted-foreground">
            <span>{t(`groups.${group}`)}</span>
            <span className="font-normal normal-case tracking-normal">{t("count", { count: rows.length })}</span>
          </h3>
          <ul className="space-y-1.5">
            {rows.map(({ person, text }) => (
              <li key={person._id}>
                <button
                  type="button"
                  onClick={() => onFocus(person._id)}
                  className="flex w-full min-w-0 items-center gap-3 rounded-lg border bg-card p-2 text-left hover:bg-accent"
                >
                  <PersonAvatar
                    name={person.name}
                    photoUrl={person.photoUrl}
                    gender={person.gender}
                    deceased={person.status === "deceased"}
                    className="size-8 ring-1 ring-offset-1"
                  />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">{person.name}</span>
                    <span className="block truncate text-xs text-muted-foreground">
                      {[text, lifeSpan(person.birthDate, person.deathDate)].filter(Boolean).join(" · ")}
                    </span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
