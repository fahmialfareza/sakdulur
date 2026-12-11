import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { SupportOptions } from "@/components/common/support-options";
import { BRAND, SITE_URL } from "@/lib/brand";
import { type LocaleParams, pageLocale } from "@/i18n/static";
import { jsonLd, languageAlternates, localePath, pageSocial } from "@/lib/seo";

export async function generateMetadata(props: LocaleParams): Promise<Metadata> {
  const locale = await pageLocale(props);
  const t = await getTranslations("support");
  return {
    title: { absolute: t("metaTitle") },
    description: t("metaDescription"),
    alternates: languageAlternates("/support", locale),
    ...pageSocial("/support", locale, t("metaTitle"), t("metaDescription")),
  };
}

export default async function SupportPage(props: LocaleParams) {
  const locale = await pageLocale(props);
  const t = await getTranslations("support");
  const tm = await getTranslations("marketing");
  const page = `${SITE_URL}${localePath(locale, "/support")}`;
  const structuredData = {
    "@context": "https://schema.org",
    "@graph": [
      { "@type": "WebPage", "@id": page, url: page, name: t("metaTitle"), description: t("metaDescription"), inLanguage: locale, about: { "@id": `${SITE_URL}/#app` } },
      {
        "@type": "BreadcrumbList",
        itemListElement: [
          { "@type": "ListItem", position: 1, name: BRAND, item: `${SITE_URL}${localePath(locale, "/")}` },
          { "@type": "ListItem", position: 2, name: tm("support"), item: page },
        ],
      },
    ],
  };
  return (
    <>
      <script type="application/ld+json" dangerouslySetInnerHTML={jsonLd(structuredData)} />
      <section className="mx-auto max-w-xl space-y-8 px-4 py-16 sm:px-6">
        <header className="space-y-3 text-center">
          <h1 className="font-display text-4xl font-semibold">{t("title")}</h1>
          <p className="text-lg text-muted-foreground">{t("intro")}</p>
        </header>
        <SupportOptions />
        <p className="text-center text-muted-foreground">{t("thanks")}</p>
      </section>
    </>
  );
}
