"use client";

import { useSyncExternalStore } from "react";
import { type AppClient, CLIENT_COOKIE, isAppClient } from "@/lib/app-client";
import { clearOfflineData } from "@/lib/offline";

/*
 * The desktop and mobile apps (apps/native, Tauri) show this same website in a native window. The app marks
 * itself with the CLIENT_COOKIE (lib/app-client.ts). Its native work is done by the app itself, not through
 * an API the page calls: it opens other sites (Google sign-in, WhatsApp, mailto) in the system browser when
 * the page navigates there, saves downloads to the Downloads folder, and loads sign-in deep links back into
 * the window. Everything here behaves as before on the web.
 */

export type Platform = "web" | AppClient;

export function nativePlatform(): Platform {
  if (typeof document === "undefined") return "web";
  // Set by the app on every page it shows (src-tauri/src/lib.rs); the bundled app has no cookie.
  const app = (window as unknown as { __SAKDULUR_APP__?: { client?: string } }).__SAKDULUR_APP__?.client;
  if (isAppClient(app)) return app;
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${CLIENT_COOKIE}=([^;]+)`));
  return match && isAppClient(match[1]) ? match[1] : "web";
}

const noopSubscribe = () => () => {};

/** "web" during server rendering and hydration, then the real platform. */
export function useNativePlatform(): Platform {
  return useSyncExternalStore(noopSubscribe, nativePlatform, () => "web");
}

function randomHex(bytes = 32) {
  const b = crypto.getRandomValues(new Uint8Array(bytes));
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}

/**
 * Google (and Apple, where the app has no native Apple sheet) sign-in runs in the system browser: Google refuses
 * app windows, and navigating there is enough, because the app sends other sites to the browser. The binding
 * cookie is set here, in the app; the API sends the one-time code back through the app's URL scheme and the app
 * loads /auth/<provider>/complete, where that cookie is read.
 */
export async function startBrowserSignIn(provider: "google" | "apple", next: string) {
  const res = await fetch(`/api/session/${provider}/start?client=app&next=${encodeURIComponent(next)}`, {
    headers: { Accept: "application/json" },
    credentials: "same-origin",
  });
  const body = (await res.json().catch(() => null)) as { url?: string } | null;
  if (!res.ok || !body?.url) throw new Error("Sign-in is unavailable");
  window.location.assign(body.url);
}

type AppleAuthorization = { identityToken: string; authorizationCode?: string; givenName?: string; familyName?: string };
type TauriInternals = { invoke: <T>(cmd: string, args?: Record<string, unknown>) => Promise<T> };

/** Platforms whose app shows Apple's own sign-in sheet (the sign-in-with-apple plugin in apps/native). */
export function hasNativeAppleSignIn(platform: Platform) {
  return platform === "ios" || platform === "macos";
}

/** Native Sign in with Apple (iPhone and Mac apps, through the app's plugin). Resolves once the session cookies are set. */
export async function signInWithAppleNative() {
  const tauri = tauriInternals();
  if (!tauri) throw new Error("Sign in with Apple is unavailable");
  const nonce = randomHex();
  // The app hashes the nonce for Apple; the API checks the token against this raw value.
  const response = await tauri.invoke<AppleAuthorization>("plugin:sakdulur|apple_authorize", { nonce });
  const name = [response.givenName, response.familyName].filter(Boolean).join(" ");
  const res = await fetch("/api/session/apple", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    credentials: "same-origin",
    body: JSON.stringify({ identityToken: response.identityToken, authorizationCode: response.authorizationCode, nonce, name }),
  });
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as { message?: string } | null;
    throw new Error(body?.message || "Sign in with Apple failed");
  }
  await clearOfflineData(); // a new session: nothing of a previous account stays on the device
}

/** The user closed Apple's sheet: not an error worth showing. */
export function isUserCancel(err: unknown) {
  const msg = err instanceof Error ? err.message : String(err);
  return /cancel|1001/i.test(msg);
}

/** The system share sheet in the app (where the window supports it); the clipboard otherwise. */
export async function shareLink(opts: { url: string; title?: string; text?: string }): Promise<"shared" | "copied"> {
  if (nativePlatform() !== "web" && typeof navigator.share === "function") {
    try {
      await navigator.share({ url: opts.url, title: opts.title, text: opts.text });
      return "shared";
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return "shared";
    }
  }
  await navigator.clipboard.writeText(opts.url);
  return "copied";
}

export type SystemNotificationPermission = "granted" | "denied" | "prompt";

const asPermission = (state: string | null | undefined): SystemNotificationPermission =>
  state === "granted" ? "granted" : state === "denied" ? "denied" : "prompt";

/**
 * The Mac app's own notifications (plugin, UNUserNotificationCenter: a real permission prompt, banners while the app
 * is in front, clicks open the page). Null when this build doesn't have them (older builds, `tauri dev`): the
 * notification plugin then.
 */
async function macNotifications<T>(cmd: string, args?: Record<string, unknown>): Promise<T | null> {
  const tauri = tauriInternals();
  if (!tauri || nativePlatform() !== "macos") return null;
  try {
    return await tauri.invoke<T>(`plugin:sakdulur|${cmd}`, args);
  } catch {
    return null;
  }
}

/** The apps' permission to show OS notifications; "denied" on the web. */
export async function systemNotificationPermission(): Promise<SystemNotificationPermission> {
  const tauri = tauriInternals();
  if (!tauri) return "denied";
  const mac = await macNotifications<string>("notification_permission");
  if (mac) return asPermission(mac);
  const granted = await tauri.invoke<boolean | null>("plugin:notification|is_permission_granted");
  return granted === true ? "granted" : granted === false ? "denied" : "prompt";
}

/** Asks for the apps' OS notification permission (the system's prompt on macOS, iOS and Android 13+). */
export async function requestSystemNotificationPermission(): Promise<SystemNotificationPermission> {
  const tauri = tauriInternals();
  if (!tauri) return "denied";
  const mac = await macNotifications<string>("notification_request");
  if (mac) return asPermission(mac);
  return asPermission(await tauri.invoke<string>("plugin:notification|request_permission"));
}

/** Shows an OS notification from the apps (nothing on the web, where public/sw.js shows pushed ones). */
export async function showSystemNotification(title: string, body: string, open?: { url: string; id: string }) {
  const tauri = tauriInternals();
  if (!tauri) return;
  if (nativePlatform() === "macos") {
    try {
      await tauri.invoke("plugin:sakdulur|notification_show", { title, body, url: open?.url, id: open?.id });
      return;
    } catch {
      // An older build: the notification plugin.
    }
  }
  await tauri.invoke("plugin:notification|notify", { options: { title, body } });
}

/** Phone apps get pushes from the API (APNs / Firebase, the app's plugin) while they are closed. */
export function hasNativePush(platform: Platform) {
  return platform === "ios" || platform === "android";
}

export type NativePushRegistration = { platform: "ios" | "android"; token: string; sandbox: boolean };

/** The phone's push token, for POST /api/me/devices. Ask for the notification permission first. */
export async function registerNativePush(): Promise<NativePushRegistration> {
  const tauri = tauriInternals();
  if (!tauri) throw new Error("unavailable");
  return tauri.invoke<NativePushRegistration>("plugin:sakdulur|push_register");
}

/** The push notification (Mac app: notification) the user clicked since the last call ({} when none). */
export async function takeOpenedPush(): Promise<{ url?: string; id?: string }> {
  const tauri = tauriInternals();
  if (!tauri) return {};
  return tauri.invoke<{ url?: string; id?: string }>("plugin:sakdulur|push_opened");
}

function tauriInternals() {
  return (window as unknown as { __TAURI_INTERNALS__?: TauriInternals }).__TAURI_INTERNALS__;
}

function blobToBase64(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(",", 2)[1] ?? "");
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(blob);
  });
}

export type SavedLocation = "gallery" | "photos" | "downloads" | "device";
export type DownloadDetail = {
  state: "started" | "finished" | "failed";
  id: string;
  name: string;
  location?: SavedLocation;
  reason?: "photos-denied";
};

/**
 * Files the phone apps save natively (plugin save_file), reported with the same "sakdulur:download" events the
 * other apps send (download toasts). Android: every download (its web view ignores them); pictures go to the
 * Gallery, other files to Downloads. iPhone: pictures, to Photos.
 */
async function saveFileNative(name: string, blob: Blob) {
  const id = `save-${Date.now()}-${Math.random().toString(36).slice(2)}`;
  const report = (detail: Omit<DownloadDetail, "id">) =>
    window.dispatchEvent(new CustomEvent<DownloadDetail>("sakdulur:download", { detail: { ...detail, id } }));
  report({ state: "started", name });
  try {
    const tauri = tauriInternals();
    if (!tauri) throw new Error("unavailable");
    const saved = await tauri.invoke<{ name: string; location: SavedLocation }>("plugin:sakdulur|save_file", {
      name,
      mime: blob.type || "application/octet-stream",
      data: await blobToBase64(blob),
    });
    report({ state: "finished", name: saved.name, location: saved.location });
  } catch (err) {
    const denied = String(err).includes("photos-denied");
    report({ state: "failed", name, reason: denied ? "photos-denied" : undefined });
  }
}

/** Downloads a same-site file link (e.g. "download my data") inside the Android app. */
export async function downloadLinkAndroid(href: string, name: string) {
  const res = await fetch(href, { credentials: "same-origin" });
  if (!res.ok) throw new Error(res.statusText);
  await saveFileNative(name, await res.blob());
}

/** A data: URL as a Blob. Not via fetch(): the site's CSP (connect-src) blocks fetching data: URLs. */
function dataUrlToBlob(url: string) {
  const [head, body = ""] = url.split(",", 2);
  const type = /^data:([^;,]+)/.exec(head)?.[1] ?? "application/octet-stream";
  const bytes = head.endsWith(";base64")
    ? Uint8Array.from(atob(body), (c) => c.charCodeAt(0))
    : new TextEncoder().encode(decodeURIComponent(body));
  return new Blob([bytes], { type });
}

/**
 * Saves a file through the browser's download (the desktop apps save it to Downloads, the iPhone app to Files).
 * Phone apps save pictures to the Gallery / Photos instead, and Android every file, via the plugin.
 */
export async function saveFile(name: string, data: Blob | string) {
  const platform = nativePlatform();
  const blob = () => (typeof data === "string" ? dataUrlToBlob(data) : data);
  const picture = typeof data === "string" ? data.startsWith("data:image/") : data.type.startsWith("image/");
  if (platform === "android" || (platform === "ios" && picture)) return saveFileNative(name, blob());
  const href = typeof data === "string" ? data : URL.createObjectURL(data);
  const a = document.createElement("a");
  a.href = href;
  a.download = name;
  a.click();
  if (typeof data !== "string") setTimeout(() => URL.revokeObjectURL(href), 10_000);
}
