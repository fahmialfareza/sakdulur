"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { useEffect, useRef } from "react";
import { keys, useMarkNotificationsRead, useNotificationSettings, useNotifications, useUpdateNotificationSettings } from "@/lib/api/hooks";
import { showSystemNotification, useNativePlatform } from "@/lib/native";
import { refreshPushSubscription, useNotificationText } from "@/lib/notifications";
import { openAppPage } from "@/lib/offline";

// The last notification the app showed as an OS notification (its createdAt, in ms).
const SHOWN_KEY = "ft-notified-at";
const MAX_AT_ONCE = 3;

/**
 * Runs once in the app shell:
 * - the apps (desktop and phones) show new inbox items as OS notifications while they run;
 * - the website hands its Web Push subscription to this session, refreshes the inbox when a push arrives, and opens
 *   the page of a clicked notification (public/sw.js);
 * - reminders follow the device's time zone.
 */
export function NotificationWatcher() {
  const platform = useNativePlatform();
  const isApp = platform !== "web";
  const qc = useQueryClient();
  const router = useRouter();
  const { data } = useNotifications({ pollInBackground: isApp });
  const settings = useNotificationSettings();
  const updateSettings = useUpdateNotificationSettings();
  const markRead = useMarkNotificationsRead();
  const text = useNotificationText();

  // Reminders arrive in the morning where the user is.
  const savedZone = settings.data?.settings.timezone;
  const zoneSent = useRef(false);
  const { mutate: saveSettings } = updateSettings;
  useEffect(() => {
    if (!savedZone || zoneSent.current) return;
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (zone && zone !== savedZone) {
      zoneSent.current = true;
      saveSettings({ timezone: zone });
    }
  }, [savedZone, saveSettings]);

  useEffect(() => {
    if (!isApp) void refreshPushSubscription();
  }, [isApp]);

  const { mutate: markOneRead } = markRead;
  useEffect(() => {
    const sw = typeof navigator !== "undefined" ? navigator.serviceWorker : undefined;
    if (!sw) return;
    const onMessage = (event: MessageEvent) => {
      const msg = event.data as { type?: string; id?: string; url?: string } | null;
      if (msg?.type === "notification") void qc.invalidateQueries({ queryKey: keys.notifications });
      if (msg?.type === "open-notification" && typeof msg.url === "string" && msg.url.startsWith("/") && !msg.url.startsWith("//")) {
        if (msg.id) markOneRead([msg.id]);
        openAppPage(router, msg.url);
      }
    };
    sw.addEventListener("message", onMessage);
    return () => sw.removeEventListener("message", onMessage);
  }, [qc, router, markOneRead]);

  useEffect(() => {
    if (!isApp || !data) return;
    const newest = Math.max(0, ...data.items.map((n) => Date.parse(n.createdAt) || 0));
    const shown = Number(localStorage.getItem(SHOWN_KEY) || 0);
    if (!shown) {
      // First run on this device: what is already in the inbox is not news.
      localStorage.setItem(SHOWN_KEY, String(newest || Date.now()));
      return;
    }
    const fresh = data.items.filter((n) => !n.read && Date.parse(n.createdAt) > shown).slice(0, MAX_AT_ONCE);
    if (newest > shown) localStorage.setItem(SHOWN_KEY, String(newest));
    for (const n of fresh.reverse()) {
      void showSystemNotification(n.data.treeName || "Sakdulur", text(n)).catch(() => undefined);
    }
  }, [data, isApp, text]);

  return null;
}
