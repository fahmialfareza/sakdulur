"use client";

import { Bell, Cake, Flower2, Mail, Pencil, ShieldCheck, UserMinus, UserPlus, UserX, type LucideIcon } from "lucide-react";
import Link from "next/link";
import { useFormatter, useNow, useTranslations } from "next-intl";
import { useMarkNotificationsRead } from "@/lib/api/hooks";
import type { AppNotification, NotificationKind } from "@/lib/api/types";
import { notificationHref, useNotificationText } from "@/lib/notifications";
import { cn } from "@/lib/utils";

const icons: Record<NotificationKind, LucideIcon> = {
  tree_activity: Pencil,
  member_joined: UserPlus,
  member_left: UserMinus,
  member_role_changed: ShieldCheck,
  member_removed: UserX,
  invite_received: Mail,
  birthday: Cake,
  death_anniversary: Flower2,
};

/** One inbox row: opens its page and marks it read. */
export function NotificationItem({ notification: n, onOpen }: { notification: AppNotification; onOpen?: () => void }) {
  const t = useTranslations("notifications");
  const format = useFormatter();
  const now = useNow({ updateInterval: 60_000 }); // "2 minutes ago" stays right while the list is open
  const text = useNotificationText();
  const markRead = useMarkNotificationsRead();
  const Icon = icons[n.kind] ?? Bell;
  return (
    <Link
      href={notificationHref(n)}
      onClick={() => {
        if (!n.read) markRead.mutate([n.id]);
        onOpen?.();
      }}
      className="flex items-start gap-3 rounded-xl px-3 py-2.5 transition-colors hover:bg-accent focus-visible:bg-accent focus-visible:outline-none"
    >
      <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-full bg-secondary text-primary">
        <Icon className="size-4" aria-hidden />
      </span>
      <span className="min-w-0 flex-1">
        <span className={cn("block text-sm leading-snug", n.read ? "text-muted-foreground" : "font-medium text-foreground")}>{text(n)}</span>
        <span className="mt-0.5 block truncate text-xs text-muted-foreground">
          {n.data.treeName && n.kind !== "invite_received" && n.kind !== "member_removed" ? `${n.data.treeName} · ` : ""}
          {format.relativeTime(new Date(n.updatedAt), now)}
        </span>
      </span>
      {n.read ? null : (
        <span className="mt-2 size-2 shrink-0 rounded-full bg-primary">
          <span className="sr-only">{t("unread")}</span>
        </span>
      )}
    </Link>
  );
}
