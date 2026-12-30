import Foundation
import UserNotifications

// OS notifications on macOS, for src/macos.rs: UNUserNotificationCenter, so the app asks for permission like a Mac
// app should and shows up in System Settings › Notifications. (The notification plugin posts through the deprecated
// NSUserNotification API, which never asks, and macOS drops those posts from the sandboxed App Store app.)
// Banners also show while the app is in front; a clicked one is kept for push_opened. Only inside an app bundle:
// UNUserNotificationCenter throws without one (`tauri dev` runs the bare binary), and the functions report
// "unavailable" (-1) there.
final class MacNotifications: NSObject, UNUserNotificationCenterDelegate {
  static let shared = MacNotifications()
  private let lock = NSLock()
  private var opened: [String: String]?

  static var available: Bool {
    Bundle.main.bundleIdentifier != nil && Bundle.main.bundleURL.pathExtension == "app"
  }

  func install() {
    guard MacNotifications.available else { return }
    UNUserNotificationCenter.current().delegate = self
  }

  func takeOpened() -> [String: String]? {
    lock.lock()
    defer { lock.unlock() }
    let tapped = opened
    opened = nil
    return tapped
  }

  func userNotificationCenter(
    _: UNUserNotificationCenter, willPresent _: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    completionHandler([.banner, .list, .sound])
  }

  func userNotificationCenter(
    _: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping () -> Void
  ) {
    if response.actionIdentifier == UNNotificationDefaultActionIdentifier {
      let info = response.notification.request.content.userInfo
      var tapped: [String: String] = [:]
      if let url = info["url"] as? String { tapped["url"] = url }
      if let id = info["id"] as? String { tapped["id"] = id }
      lock.lock()
      opened = tapped
      lock.unlock()
    }
    completionHandler()
  }
}

private func permissionCode(_ status: UNAuthorizationStatus) -> Int32 {
  switch status {
  case .authorized, .provisional: return 1
  case .denied: return 2
  default: return 0  // not asked yet
  }
}

/// Called once when the plugin starts, so a click that launches the app is not missed.
@_cdecl("sakdulur_notifications_init")
public func sakdulurNotificationsInit() {
  MacNotifications.shared.install()
}

/// 1 granted, 2 denied, 0 not asked yet, -1 unavailable. Blocks briefly; not on the main thread.
@_cdecl("sakdulur_notification_permission")
public func sakdulurNotificationPermission() -> Int32 {
  guard MacNotifications.available else { return -1 }
  let done = DispatchSemaphore(value: 0)
  var code: Int32 = 0
  UNUserNotificationCenter.current().getNotificationSettings { settings in
    code = permissionCode(settings.authorizationStatus)
    done.signal()
  }
  done.wait()
  return code
}

/// Shows the system's prompt the first time; the resulting state like sakdulur_notification_permission. Blocks
/// until the user answers; not on the main thread.
@_cdecl("sakdulur_notification_request")
public func sakdulurNotificationRequest() -> Int32 {
  guard MacNotifications.available else { return -1 }
  let done = DispatchSemaphore(value: 0)
  UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in done.signal() }
  done.wait()
  return sakdulurNotificationPermission()
}

/// Shows a notification; `url` and `id` (may be empty) come back from push_opened when it is clicked. 0 when it was
/// handed to the system, -1 when unavailable.
@_cdecl("sakdulur_notification_show")
public func sakdulurNotificationShow(
  title: UnsafePointer<CChar>, body: UnsafePointer<CChar>, url: UnsafePointer<CChar>, id: UnsafePointer<CChar>
) -> Int32 {
  guard MacNotifications.available else { return -1 }
  let content = UNMutableNotificationContent()
  content.title = String(cString: title)
  content.body = String(cString: body)
  content.sound = .default
  var info: [String: String] = [:]
  let url = String(cString: url)
  let id = String(cString: id)
  if !url.isEmpty { info["url"] = url }
  if !id.isEmpty { info["id"] = id }
  content.userInfo = info
  let request = UNNotificationRequest(identifier: id.isEmpty ? UUID().uuidString : id, content: content, trigger: nil)
  UNUserNotificationCenter.current().add(request)
  return 0
}

/// The notification clicked since the last call as {"url":…,"id":…} JSON (strdup'ed), or null.
@_cdecl("sakdulur_notification_opened")
public func sakdulurNotificationOpened() -> UnsafeMutablePointer<CChar>? {
  guard let tapped = MacNotifications.shared.takeOpened(),
    let data = try? JSONSerialization.data(withJSONObject: tapped),
    let json = String(data: data, encoding: .utf8)
  else { return nil }
  return strdup(json)
}
