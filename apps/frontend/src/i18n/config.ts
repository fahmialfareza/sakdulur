// Shared by middleware.ts (edge), the next-intl request config, the language switcher route and the session cookies.
export const locales = ["en", "id", "es"] as const;
export type Locale = (typeof locales)[number];
export const LOCALE_COOKIE = "NEXT_LOCALE";
export const LOCALE_COOKIE_MAX_AGE = 365 * 24 * 60 * 60;

export function isLocale(value: string | null | undefined): value is Locale {
  return !!value && (locales as readonly string[]).includes(value);
}

// Names in the language switcher, each in its own language.
export const LOCALE_LABELS: Record<Locale, string> = { en: "English", id: "Bahasa Indonesia", es: "Español" };
// Open Graph og:locale per language.
export const OG_LOCALES: Record<Locale, string> = { en: "en_US", id: "id_ID", es: "es_ES" };

// Countries whose visitors get a language other than English when they have not chosen one.
const SPANISH_COUNTRIES = [
  "ES", "MX", "AR", "CO", "CL", "PE", "VE", "EC", "GT", "CU", "BO", "DO", "HN", "PY", "SV", "NI", "CR", "PA", "UY", "PR", "GQ",
];
const COUNTRY_LOCALES: Record<string, Locale> = { ID: "id", ...Object.fromEntries(SPANISH_COUNTRIES.map((c) => [c, "es" as const])) };

/**
 * Language of a request without a language URL (public pages also have /en/... and /id/..., see middleware.ts):
 * 0. ?lang=en|id|es: kept for links into the locale-free app pages (old public ?lang= URLs redirect to /en, /id)
 * 1. the account's language: copied into the NEXT_LOCALE cookie at sign-in (lib/server/session.ts)
 * 2. the NEXT_LOCALE cookie: the last choice in this browser (language switcher)
 * 3. the visitor's country from the IP: Cloudflare's cf-ipcountry header (Vercel's as a fallback)
 * 4. the browser's Accept-Language, when the country is unknown (local development), else English
 */
export function pickLocale(from: { lang?: string | null; cookie?: string | null; country?: string | null; acceptLanguage?: string | null }): Locale {
  if (isLocale(from.lang)) return from.lang;
  if (isLocale(from.cookie)) return from.cookie;
  const country = (from.country ?? "").toUpperCase();
  // XX = unknown, T1 = Tor: no real location.
  if (/^[A-Z]{2}$/.test(country) && country !== "XX" && country !== "T1") {
    return COUNTRY_LOCALES[country] ?? "en";
  }
  return localeFromLanguage(from.acceptLanguage);
}

/** The app language for a browser language or the start of an Accept-Language header ("es-MX,es;q=0.9" = "es"). */
export function localeFromLanguage(language: string | null | undefined): Locale {
  const lang = (language ?? "").trim().toLowerCase();
  if (/^(id|in)\b/.test(lang)) return "id";
  if (/^es\b/.test(lang)) return "es";
  return "en";
}
