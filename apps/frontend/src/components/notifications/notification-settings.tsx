"use client";

import { Loader2 } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { Section } from "@/components/common/page";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { errorMessage } from "@/lib/api/client";
import { useNotificationSettings, useUpdateNotificationSettings } from "@/lib/api/hooks";
import type { NotificationSettings } from "@/lib/api/types";
import {
  hasNativePush,
  requestSystemNotificationPermission,
  systemNotificationPermission,
  useNativePlatform,
  type SystemNotificationPermission,
} from "@/lib/native";
import { disablePush, enablePush, pushState, registerDevicePush, useDevicePush, type PushState } from "@/lib/notifications";

type Category = keyof Omit<NotificationSettings, "timezone">;
const CATEGORIES: Category[] = ["activity", "membership", "invites", "reminders"];

/** The account page's notification settings: this device, then what to be notified about. */
export function NotificationSettingsSection() {
  const t = useTranslations("notifications");
  const isApp = useNativePlatform() !== "web";
  const { data } = useNotificationSettings();
  const update = useUpdateNotificationSettings();
  const settings = data?.settings;
  // Opened from the notifications page (/app/account#notifications): the app router doesn't scroll to anchors.
  const ready = !!data;
  useEffect(() => {
    if (ready && window.location.hash === "#notifications") document.getElementById("notifications")?.scrollIntoView();
  }, [ready]);
  return (
    <Section id="notifications" title={t("settingsTitle")} description={t("settingsHelp")}>
      {isApp ? <AppDevice /> : <WebDevice vapidPublicKey={data?.vapidPublicKey ?? ""} loaded={!!data} />}
      <ul className="mt-4 divide-y border-t">
        {CATEGORIES.map((key) => (
          <li key={key} className="flex items-start justify-between gap-4 py-3">
            <label htmlFor={`notify-${key}`} className="min-w-0 space-y-0.5">
              <span className="block text-sm font-medium">{t(key)}</span>
              <span className="block text-xs text-muted-foreground">
                {key === "reminders" ? t("remindersHelp", { timezone: settings?.timezone ?? "" }) : t(`${key}Help`)}
              </span>
            </label>
            <Switch
              id={`notify-${key}`}
              checked={settings?.[key] ?? true}
              disabled={!settings}
              onCheckedChange={(on) => update.mutate({ [key]: on }, { onError: (err) => toast.error(errorMessage(err)) })}
            />
          </li>
        ))}
      </ul>
    </Section>
  );
}

function DeviceRow({ title, help, children }: { title: string; help: string; children?: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-secondary/50 p-4 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0 space-y-0.5">
        <p className="text-sm font-medium">{title}</p>
        <p className="text-xs text-muted-foreground">{help}</p>
      </div>
      {children ? <div className="shrink-0">{children}</div> : null}
    </div>
  );
}

/** The website: Web Push on this browser. */
function WebDevice({ vapidPublicKey, loaded }: { vapidPublicKey: string; loaded: boolean }) {
  const t = useTranslations("notifications");
  const [state, setState] = useState<PushState | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    void pushState().then(setState);
  }, []);

  async function change(on: boolean) {
    setBusy(true);
    try {
      const next = on ? await enablePush(vapidPublicKey) : await disablePush();
      setState(next);
      if (next === "on") toast.success(t("pushTurnedOn"));
      else if (!on) toast.success(t("pushTurnedOff"));
    } catch (err) {
      toast.error(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  if (!state || !loaded) return <DeviceRow title={t("pushTitle")} help={t("pushHelp")} />;
  const unavailable = !vapidPublicKey && state !== "on";
  const help =
    state === "install"
      ? t("pushInstall")
      : state === "unsupported"
        ? t("pushUnsupported")
        : state === "denied"
          ? t("pushDenied")
          : unavailable
            ? t("pushUnavailable")
            : t("pushHelp");
  return (
    <DeviceRow title={t("pushTitle")} help={help}>
      {state === "on" ? (
        <div className="flex items-center gap-2">
          <Badge variant="secondary">{t("on")}</Badge>
          <Button variant="outline" size="sm" disabled={busy} onClick={() => change(false)}>
            {t("turnOff")}
          </Button>
        </div>
      ) : state === "off" && !unavailable ? (
        <Button size="sm" disabled={busy} onClick={() => change(true)}>
          {busy ? <Loader2 className="size-4 animate-spin" aria-hidden /> : null} {t("turnOn")}
        </Button>
      ) : null}
    </DeviceRow>
  );
}

/** The apps: permission to show OS notifications (pushed to phones, shown by desktop apps while they run). */
function AppDevice() {
  const t = useTranslations("notifications");
  const phone = hasNativePush(useNativePlatform());
  const devicePush = useDevicePush();
  const [permission, setPermission] = useState<SystemNotificationPermission | null>(null);
  useEffect(() => {
    systemNotificationPermission()
      .then(setPermission)
      .catch(() => setPermission("denied"));
  }, []);
  return (
    <DeviceRow title={t("appTitle")} help={permission === "denied" ? t("appDenied") : phone && devicePush ? t("appPhoneHelp") : t("appHelp")}>
      {permission === "granted" ? (
        <Badge variant="secondary">{t("on")}</Badge>
      ) : permission === "prompt" ? (
        <Button
          size="sm"
          onClick={() =>
            requestSystemNotificationPermission()
              .then((state) => {
                setPermission(state);
                if (phone && state === "granted") void registerDevicePush();
              })
              .catch((err) => toast.error(errorMessage(err)))
          }
        >
          {t("allow")}
        </Button>
      ) : null}
    </DeviceRow>
  );
}
