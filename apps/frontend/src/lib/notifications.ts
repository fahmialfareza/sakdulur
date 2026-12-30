"use client";

import { useTranslations } from "next-intl";
import { useCallback, useSyncExternalStore } from "react";
import { api } from "@/lib/api/client";
import type { AppNotification } from "@/lib/api/types";
import { registerNativePush, systemNotificationPermission } from "@/lib/native";

// Notifications: the inbox text and links (the API's push messages are written the same way, in the Go backend's
// notifications.go), Web Push on the website (public/sw.js shows what the API pushes), and the phone apps' pushes
// (APNs / Firebase, registerDevicePush). The desktop apps show new inbox items as OS notifications instead
// (notification-watcher.tsx).

/** The app page a notification opens. */
export function notificationHref(n: AppNotification): string {
  const tree = n.treeId ? `/app/t/${n.treeId}` : "";
  switch (n.kind) {
    case "tree_activity":
    case "member_role_changed":
      return tree || "/app";
    case "member_joined":
    case "member_left":
      return tree ? `${tree}/members` : "/app";
    case "birthday":
    case "death_anniversary":
      return tree && n.data.personId ? `${tree}?person=${encodeURIComponent(n.data.personId)}` : tree || "/app";
    default:
      return "/app/notifications";
  }
}

/** Writes a notification's sentence in the interface language. */
export function useNotificationText() {
  const t = useTranslations("notifications");
  const tr = useTranslations("roles");
  return useCallback(
    (n: AppNotification): string => {
      const d = n.data;
      const someone = t("someone");
      const tree = d.treeName ?? "";
      const role = d.role ? tr(d.role).toLowerCase() : "";
      switch (n.kind) {
        case "tree_activity":
          return t("treeActivity", { actor: d.actorName || someone, tree, count: n.count });
        case "member_joined":
          return t("memberJoined", { member: d.memberName || someone, tree, role });
        case "member_left":
          return t("memberLeft", { member: d.memberName || someone, tree });
        case "member_role_changed":
          return t("memberRoleChanged", { actor: d.actorName || someone, tree, role });
        case "member_removed":
          return t("memberRemoved", { actor: d.actorName || someone, tree });
        case "invite_received":
          return t("inviteReceived", { actor: d.actorName || someone, tree });
        case "birthday":
          return d.years ? t("birthday", { person: d.personName ?? "", years: d.years }) : t("birthdayNoAge", { person: d.personName ?? "" });
        case "death_anniversary":
          return t("deathAnniversary", { person: d.personName ?? "", years: d.years ?? 0 });
        default:
          return "";
      }
    },
    [t, tr],
  );
}

// ---- Web Push (website only) ----

export type PushState = "unsupported" | "install" | "denied" | "off" | "on";

const isIOS = () => /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
const isStandalone = () =>
  window.matchMedia?.("(display-mode: standalone)").matches || (navigator as Navigator & { standalone?: boolean }).standalone === true;

async function registration(): Promise<ServiceWorkerRegistration | null> {
  if (!("serviceWorker" in navigator)) return null;
  return (await navigator.serviceWorker.getRegistration("/")) ?? null;
}

/**
 * Whether this browser can get pushes, and whether it does. iPhones and iPads only allow it once the site was added
 * to the Home Screen ("install").
 */
export async function pushState(): Promise<PushState> {
  if (typeof window === "undefined" || !("Notification" in window) || !("PushManager" in window) || !("serviceWorker" in navigator)) {
    return isIOS() && !isStandalone() ? "install" : "unsupported";
  }
  if (Notification.permission === "denied") return "denied";
  const reg = await registration();
  if (!reg) return "unsupported"; // no service worker (development builds)
  return (await reg.pushManager.getSubscription()) ? "on" : "off";
}

function keyBytes(base64url: string): Uint8Array<ArrayBuffer> {
  const base64 = (base64url + "=".repeat((4 - (base64url.length % 4)) % 4)).replace(/-/g, "+").replace(/_/g, "/");
  const raw = atob(base64);
  const out = new Uint8Array(new ArrayBuffer(raw.length));
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

/** What the API stores of a subscription (POST /api/me/push-subscriptions). */
function subscriptionBody(sub: PushSubscription) {
  const json = sub.toJSON();
  return { endpoint: sub.endpoint, keys: { p256dh: json.keys?.p256dh ?? "", auth: json.keys?.auth ?? "" } };
}

/** Asks for permission and subscribes this browser. Returns the resulting state. */
export async function enablePush(vapidPublicKey: string): Promise<PushState> {
  const reg = await registration();
  if (!reg || !vapidPublicKey) return "unsupported";
  const permission = await Notification.requestPermission();
  if (permission !== "granted") return permission === "denied" ? "denied" : "off";
  let sub = await reg.pushManager.getSubscription();
  // A subscription made with another key (keys were rotated) can't be used.
  if (sub && sub.options.applicationServerKey) {
    const current = new Uint8Array(sub.options.applicationServerKey);
    const wanted = keyBytes(vapidPublicKey);
    if (current.length !== wanted.length || current.some((b, i) => b !== wanted[i])) {
      await sub.unsubscribe();
      sub = null;
    }
  }
  sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(vapidPublicKey) });
  try {
    await api.post("/api/me/push-subscriptions", subscriptionBody(sub));
  } catch (err) {
    await sub.unsubscribe().catch(() => undefined);
    throw err;
  }
  return "on";
}

/** Stops pushes to this browser. */
export async function disablePush(): Promise<PushState> {
  const sub = await (await registration())?.pushManager.getSubscription();
  if (sub) {
    await api.delete("/api/me/push-subscriptions", { endpoint: sub.endpoint }).catch(() => undefined);
    await sub.unsubscribe();
  }
  return "off";
}

/**
 * Pushes go to the session that subscribed. After signing in again the browser still has its subscription, so it
 * is handed to the current session.
 */
export async function refreshPushSubscription() {
  try {
    if (!("Notification" in window) || Notification.permission !== "granted") return;
    const sub = await (await registration())?.pushManager.getSubscription();
    if (sub) await api.post("/api/me/push-subscriptions", subscriptionBody(sub));
  } catch {
    // Offline, or push is off on the server: try again next time.
  }
}

/** On sign-out: this browser stops getting the account's notifications (no request: the session is ending). */
export async function dropPushSubscription() {
  try {
    const sub = await (await registration())?.pushManager.getSubscription();
    await sub?.unsubscribe();
  } catch {
    // ignore
  }
}

// ---- Phone apps (iPhone and Android) ----

/**
 * Hands the phone's push token to the API (POST /api/me/devices) for this session; signing out removes it with the
 * session. Only once the user allowed notifications. Resolves whether pushes now reach this phone.
 */
export async function registerDevicePush(): Promise<boolean> {
  let on = false;
  try {
    if ((await systemNotificationPermission()) === "granted") {
      await api.post("/api/me/devices", await registerNativePush());
      on = true;
    }
  } catch {
    // A build without push, offline, or push is off on the server: the app shows notifications while it runs.
  }
  setDevicePush(on);
  return on;
}

// Whether this phone gets pushes: null until registerDevicePush has answered.
let devicePush: boolean | null = null;
const devicePushListeners = new Set<() => void>();

function setDevicePush(on: boolean) {
  devicePush = on;
  devicePushListeners.forEach((l) => l());
}

function subscribeDevicePush(listener: () => void) {
  devicePushListeners.add(listener);
  return () => devicePushListeners.delete(listener);
}

export function useDevicePush(): boolean | null {
  return useSyncExternalStore(subscribeDevicePush, () => devicePush, () => null);
}
