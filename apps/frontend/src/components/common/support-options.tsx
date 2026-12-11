"use client";

import { ArrowUpRight, Coffee, Globe } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { SUPPORT_PAYPAL_URL, SUPPORT_SAWERIA_URL } from "@/lib/brand";
import { useNativePlatform } from "@/lib/native";
import { cn } from "@/lib/utils";

/**
 * Apple's App Store builds don't link to donations (guideline 3.1.1 asks for in-app purchase there), so the
 * "Support Sakdulur" entries stay hidden in the iPhone, iPad and Mac apps. The website shows them everywhere.
 */
export function useShowSupport() {
  const platform = useNativePlatform();
  return platform !== "ios" && platform !== "macos";
}

/** The two ways to donate. Indonesian puts Saweria first, other languages PayPal. */
export function SupportOptions({ className }: { className?: string }) {
  const t = useTranslations("support");
  const locale = useLocale();
  const saweria = { key: "saweria", href: SUPPORT_SAWERIA_URL, icon: Coffee, label: t("saweria"), hint: t("saweriaHint") };
  const paypal = { key: "paypal", href: SUPPORT_PAYPAL_URL, icon: Globe, label: t("paypal"), hint: t("paypalHint") };
  const options = locale === "id" ? [saweria, paypal] : [paypal, saweria];
  return (
    <ul className={cn("flex flex-col gap-3", className)}>
      {options.map((o) => (
        <li key={o.key}>
          <a
            href={o.href}
            target="_blank"
            rel="noopener noreferrer"
            className="group flex items-center gap-4 rounded-2xl border bg-card p-4 transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <span className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
              <o.icon className="size-5" aria-hidden />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block font-medium">{o.label}</span>
              <span className="block text-sm text-muted-foreground">{o.hint}</span>
            </span>
            <ArrowUpRight className="size-4 shrink-0 text-muted-foreground transition-colors group-hover:text-foreground" aria-hidden />
          </a>
        </li>
      ))}
    </ul>
  );
}
