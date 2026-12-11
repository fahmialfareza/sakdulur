"use client";

import { useTranslations } from "next-intl";
import { SupportOptions } from "@/components/common/support-options";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";

/**
 * "Support Sakdulur" inside the app. A dialog rather than a link to /support: the desktop and mobile apps have
 * no public pages, and the donation sites themselves open in the system browser there.
 */
export function SupportDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useTranslations("support");
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("title")}</DialogTitle>
          <DialogDescription>{t("intro")}</DialogDescription>
        </DialogHeader>
        <SupportOptions />
        <p className="text-center text-sm text-muted-foreground">{t("thanks")}</p>
      </DialogContent>
    </Dialog>
  );
}
