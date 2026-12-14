import type { GraphPerson } from "@/lib/api/types";
import { yearOf } from "@/lib/format";

export interface UpcomingBirthday {
  person: GraphPerson;
  /** Days from today: 0 = today. */
  daysAway: number;
  /** The age they turn on that birthday. */
  age: number;
  month: number;
  day: number;
}

const DAY_MS = 86_400_000;

const isLeap = (y: number) => (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0;

/**
 * Birthdays of living people within the next `withinDays` days (today included), soonest first.
 * Only full dates count (day precision): a month or a year alone doesn't say which day to celebrate.
 * Stored dates are UTC midnights, so the month and day come straight from the ISO string; "today" is the
 * viewer's local date. A 29 February birthday falls on 28 February in other years.
 */
export function upcomingBirthdays(people: GraphPerson[], today: Date, withinDays = 30): UpcomingBirthday[] {
  const start = Date.UTC(today.getFullYear(), today.getMonth(), today.getDate());
  const out: UpcomingBirthday[] = [];
  for (const person of people) {
    if (person.status === "deceased" || (person.birthDatePrecision ?? "day") !== "day") continue;
    const birthYear = yearOf(person.birthDate);
    if (!birthYear) continue;
    const month = Number(person.birthDate!.slice(5, 7));
    const day = Number(person.birthDate!.slice(8, 10));
    if (!month || !day) continue;
    for (const year of [today.getFullYear(), today.getFullYear() + 1]) {
      const d = month === 2 && day === 29 && !isLeap(year) ? 28 : day;
      const daysAway = Math.round((Date.UTC(year, month - 1, d) - start) / DAY_MS);
      if (daysAway < 0) continue;
      if (daysAway <= withinDays && year > birthYear) out.push({ person, daysAway, age: year - birthYear, month, day });
      break;
    }
  }
  return out.sort((a, b) => a.daysAway - b.daysAway || a.person.name.localeCompare(b.person.name));
}
