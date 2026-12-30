import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { Notifications } from "@/components/pages/notifications";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("notifications");
  return { title: t("title") };
}

export default function NotificationsPage() {
  return <Notifications />;
}
