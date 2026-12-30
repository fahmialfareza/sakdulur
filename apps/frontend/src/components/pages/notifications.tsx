"use client";

import { BellOff, CheckCheck, Loader2, Settings } from "lucide-react";
import Link from "next/link";
import { useTranslations } from "next-intl";
import { EmptyState, PageContainer, PageHeader } from "@/components/common/page";
import { NotificationItem } from "@/components/notifications/notification-item";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useMarkNotificationsRead, useNotificationHistory } from "@/lib/api/hooks";

/** /app/notifications: every notification, newest first. */
export function Notifications() {
  const t = useTranslations("notifications");
  const history = useNotificationHistory();
  const markRead = useMarkNotificationsRead();
  const items = history.data?.pages.flatMap((p) => p.items) ?? [];
  const unread = history.data?.pages[0]?.unread ?? 0;
  return (
    <PageContainer className="max-w-3xl">
      <PageHeader
        title={t("title")}
        description={t("description")}
        actions={
          <>
            {unread > 0 ? (
              <Button variant="outline" size="sm" disabled={markRead.isPending} onClick={() => markRead.mutate(undefined)}>
                <CheckCheck className="size-4" aria-hidden /> {t("markAllRead")}
              </Button>
            ) : null}
            <Button asChild variant="ghost" size="sm">
              <Link href="/app/account#notifications">
                <Settings className="size-4" aria-hidden /> {t("settingsLink")}
              </Link>
            </Button>
          </>
        }
      />
      {history.isPending ? (
        <div className="space-y-2">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-14 rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <EmptyState icon={BellOff} title={t("empty")} description={t("emptyHint")} />
      ) : (
        <div className="rounded-2xl border bg-card p-1.5 shadow-[var(--shadow-soft)]">
          {items.map((n) => (
            <NotificationItem key={n.id} notification={n} />
          ))}
          {history.hasNextPage ? (
            <div className="p-2 text-center">
              <Button variant="ghost" size="sm" disabled={history.isFetchingNextPage} onClick={() => void history.fetchNextPage()}>
                {history.isFetchingNextPage ? <Loader2 className="size-4 animate-spin" aria-hidden /> : null} {t("loadMore")}
              </Button>
            </div>
          ) : null}
        </div>
      )}
    </PageContainer>
  );
}
