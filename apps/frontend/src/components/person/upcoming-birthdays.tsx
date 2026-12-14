"use client";

import { Cake } from "lucide-react";
import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { useMemo, useState, useSyncExternalStore } from "react";
import { PersonAvatar } from "@/components/common/person-avatar";
import { Button } from "@/components/ui/button";
import type { GraphPerson } from "@/lib/api/types";
import { upcomingBirthdays } from "@/lib/birthdays";
import { formatDayMonth } from "@/lib/format";
import { cn } from "@/lib/utils";

const COLLAPSED = 6;
const noSubscribe = () => () => {};

/** Living people whose birthday is in the next 30 days; nothing when there are none. */
export function UpcomingBirthdays({ treeId, people }: { treeId: string; people: GraphPerson[] }) {
  const t = useTranslations("birthdays");
  const locale = useLocale();
  const [showAll, setShowAll] = useState(false);
  // "Today" is the viewer's date: render in the browser only, so a server render can't disagree with it.
  const inBrowser = useSyncExternalStore(noSubscribe, () => true, () => false);
  const items = useMemo(() => (inBrowser ? upcomingBirthdays(people, new Date()) : []), [inBrowser, people]);
  if (!items.length) return null;
  const shown = showAll ? items : items.slice(0, COLLAPSED);

  return (
    <section aria-labelledby="upcoming-birthdays" className="space-y-3 rounded-2xl bg-secondary/40 p-4 sm:p-5">
      <h2 id="upcoming-birthdays" className="flex items-center gap-2 font-display text-lg font-semibold">
        <Cake className="size-5 text-primary" aria-hidden /> {t("title")}
      </h2>
      <ul className="grid gap-3 sm:grid-cols-2">
        {shown.map(({ person: p, daysAway, age, month, day }) => (
          <li key={p._id}>
            <Link
              href={`/app/t/${treeId}?focus=${p._id}&person=${p._id}`}
              className="flex items-center gap-4 rounded-xl border bg-card p-4 shadow-[var(--shadow-soft)] transition-shadow hover:shadow-[var(--shadow-lift)] focus-visible:ring-2 focus-visible:ring-ring"
            >
              <PersonAvatar name={p.name} photoUrl={p.photoUrl} gender={p.gender} />
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{p.name}</span>
                <span className="block text-sm text-muted-foreground">
                  {formatDayMonth(month, day, locale)} · {t("turns", { age })}
                </span>
              </span>
              <span
                className={cn(
                  "shrink-0 rounded-full px-2.5 py-0.5 text-xs font-semibold",
                  daysAway === 0 ? "bg-primary text-primary-foreground" : "bg-secondary text-secondary-foreground",
                )}
              >
                {daysAway === 0 ? t("today") : daysAway === 1 ? t("tomorrow") : t("inDays", { count: daysAway })}
              </span>
            </Link>
          </li>
        ))}
      </ul>
      {items.length > COLLAPSED ? (
        <Button variant="ghost" size="sm" onClick={() => setShowAll((v) => !v)}>
          {showAll ? t("showLess") : t("showAll", { count: items.length })}
        </Button>
      ) : null}
    </section>
  );
}
