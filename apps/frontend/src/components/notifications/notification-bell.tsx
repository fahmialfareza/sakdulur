"use client";

import { Bell, CheckCheck } from "lucide-react";
import Link from "next/link";
import { useTranslations } from "next-intl";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useMarkNotificationsRead, useNotifications } from "@/lib/api/hooks";
import { cn } from "@/lib/utils";
import { NotificationItem } from "./notification-item";

const SHOWN = 8;

/** The bell with the unread count; opens the latest notifications. */
export function NotificationBell({ align = "end", className }: { align?: "start" | "end"; className?: string }) {
  const t = useTranslations("notifications");
  const { data } = useNotifications();
  const markRead = useMarkNotificationsRead();
  const [open, setOpen] = useState(false);
  const unread = data?.unread ?? 0;
  const items = data?.items.slice(0, SHOWN) ?? [];
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className={cn("relative shrink-0", className)}
          aria-label={unread > 0 ? t("bellUnread", { count: unread }) : t("title")}
        >
          <Bell className="size-5" aria-hidden />
          {unread > 0 ? (
            <span
              aria-hidden
              className="absolute right-1 top-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[10px] font-semibold leading-none text-primary-foreground"
            >
              {unread > 99 ? "99+" : unread}
            </span>
          ) : null}
        </Button>
      </PopoverTrigger>
      <PopoverContent align={align} className="w-[min(24rem,calc(100vw-1.5rem))] p-0">
        <div className="flex items-center justify-between gap-2 border-b px-4 py-3">
          <h2 className="font-display text-base font-semibold">{t("title")}</h2>
          {unread > 0 ? (
            <Button variant="ghost" size="sm" disabled={markRead.isPending} onClick={() => markRead.mutate(undefined)}>
              <CheckCheck className="size-4" aria-hidden /> {t("markAllRead")}
            </Button>
          ) : null}
        </div>
        <div className="max-h-[min(28rem,60dvh)] overflow-y-auto p-1.5">
          {items.length > 0 ? (
            items.map((n) => <NotificationItem key={n.id} notification={n} onOpen={() => setOpen(false)} />)
          ) : (
            <p className="px-3 py-8 text-center text-sm text-muted-foreground">{t("empty")}</p>
          )}
        </div>
        <div className="border-t p-1.5">
          <Link
            href="/app/notifications"
            onClick={() => setOpen(false)}
            className="block rounded-lg px-3 py-2 text-center text-sm font-medium text-primary hover:bg-accent"
          >
            {t("seeAll")}
          </Link>
        </div>
      </PopoverContent>
    </Popover>
  );
}
