import type { MetadataRoute } from "next";
import { SITE_URL } from "@/lib/brand";
import { guides } from "@/lib/guides-content";
import { LEGAL_UPDATED } from "@/lib/legal-content";
import { locales } from "@/i18n/config";
import { localePath } from "@/lib/seo";

// Public pages only. Each is listed once per language (/en, /id, /es) with hreflang alternates, so every
// language version gets indexed.
const PAGES: { path: string; priority: number; changeFrequency: "monthly" | "yearly"; lastModified?: string }[] = [
  { path: "/", priority: 1, changeFrequency: "monthly" },
  { path: "/download", priority: 0.8, changeFrequency: "monthly" },
  { path: "/guides", priority: 0.6, changeFrequency: "monthly" },
  // All languages share one entry set: the latest of their update dates (ISO dates compare as strings).
  ...guides("en").map((g, i) => {
    const updated = locales.map((l) => guides(l)[i].updated).reduce((a, b) => (b > a ? b : a));
    return { path: `/guides/${g.slug}`, priority: 0.7, changeFrequency: "monthly" as const, lastModified: updated };
  }),
  { path: "/support", priority: 0.4, changeFrequency: "yearly" },
  { path: "/privacy", priority: 0.3, changeFrequency: "yearly", lastModified: LEGAL_UPDATED },
  { path: "/terms", priority: 0.3, changeFrequency: "yearly", lastModified: LEGAL_UPDATED },
];

export default function sitemap(): MetadataRoute.Sitemap {
  const now = new Date();
  return PAGES.flatMap(({ path, priority, changeFrequency, lastModified }) => {
    const url = (lang: string) => `${SITE_URL}${localePath(lang, path)}`;
    const languages: Record<string, string> = { ...Object.fromEntries(locales.map((l) => [l, url(l)])), "x-default": url("en") };
    return locales.map((lang) => ({
      url: languages[lang],
      lastModified: lastModified ? new Date(lastModified) : now,
      changeFrequency,
      priority,
      alternates: { languages },
    }));
  });
}
