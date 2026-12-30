import ObjectiveC
import Tauri
import UIKit
import UserNotifications

// Push notifications from the API (APNs), see ../src/lib.rs:
// - registration: the device token comes to the app delegate, which belongs to Tauri (tao), so the two
//   remote-notification callbacks are added to its class at runtime;
// - the notification center delegate wraps the notification plugin's (registered before this plugin, in the app's
//   lib.rs): pushes show as banners while the app is open and a tapped one is kept for push_opened; local
//   notifications go to the notification plugin as before.
final class PushCenter: NSObject, UNUserNotificationCenterDelegate {
  static let shared = PushCenter()

  private var forward: UNUserNotificationCenterDelegate?
  private var waiting: [Invoke] = []
  private var opened: [String: String]?
  private var hooked = false

  // Main thread.
  func install() {
    let center = UNUserNotificationCenter.current()
    guard center.delegate !== self else { return }
    forward = center.delegate
    center.delegate = self
  }

  func register(_ invoke: Invoke) {
    DispatchQueue.main.async {
      self.install()
      self.hookAppDelegate()
      self.waiting.append(invoke)
      UIApplication.shared.registerForRemoteNotifications()
      DispatchQueue.main.asyncAfter(deadline: .now() + 30) {
        guard let i = self.waiting.firstIndex(where: { $0 === invoke }) else { return }
        self.waiting.remove(at: i)
        invoke.reject("push registration timed out")
      }
    }
  }

  func takeOpened(_ invoke: Invoke) {
    DispatchQueue.main.async {
      let tapped = self.opened ?? [:]
      self.opened = nil
      invoke.resolve(tapped)
    }
  }

  private func didRegister(_ token: Data) {
    let hex = token.map { String(format: "%02x", $0) }.joined()
    let result: JsonObject = ["platform": "ios", "token": hex, "sandbox": PushCenter.sandbox]
    let invokes = waiting
    waiting = []
    invokes.forEach { $0.resolve(result) }
  }

  private func didFail(_ error: Error) {
    let invokes = waiting
    waiting = []
    invokes.forEach { $0.reject(error.localizedDescription) }
  }

  // Development-signed builds get sandbox tokens: their embedded profile says aps-environment "development". App
  // Store and TestFlight builds have no embedded profile (or "production").
  static let sandbox: Bool = {
    guard let path = Bundle.main.path(forResource: "embedded", ofType: "mobileprovision"),
      let data = FileManager.default.contents(atPath: path),
      let text = String(data: data, encoding: .isoLatin1),
      let key = text.range(of: "<key>aps-environment</key>")
    else { return false }
    let rest = text[key.upperBound...]
    guard let open = rest.range(of: "<string>"), let close = rest.range(of: "</string>"), open.upperBound <= close.lowerBound
    else { return false }
    return rest[open.upperBound..<close.lowerBound].trimmingCharacters(in: .whitespacesAndNewlines) == "development"
  }()

  // Adds application(_:didRegisterForRemoteNotificationsWithDeviceToken:) and
  // application(_:didFailToRegisterForRemoteNotificationsWithError:) to the app delegate's class, calling an
  // implementation it already has after ours.
  private func hookAppDelegate() {
    guard !hooked, let delegate = UIApplication.shared.delegate else { return }
    hooked = true
    let cls: AnyClass = type(of: delegate)

    let registered = #selector(UIApplicationDelegate.application(_:didRegisterForRemoteNotificationsWithDeviceToken:))
    typealias RegisteredIMP = @convention(c) (AnyObject, Selector, UIApplication, Data) -> Void
    var previousRegistered: RegisteredIMP?
    if let method = class_getInstanceMethod(cls, registered) {
      previousRegistered = unsafeBitCast(method_getImplementation(method), to: RegisteredIMP.self)
    }
    let onRegistered: @convention(block) (AnyObject, UIApplication, Data) -> Void = { obj, app, token in
      PushCenter.shared.didRegister(token)
      previousRegistered?(obj, registered, app, token)
    }
    replace(cls, registered, imp_implementationWithBlock(onRegistered), "v@:@@")

    let failed = #selector(UIApplicationDelegate.application(_:didFailToRegisterForRemoteNotificationsWithError:))
    typealias FailedIMP = @convention(c) (AnyObject, Selector, UIApplication, NSError) -> Void
    var previousFailed: FailedIMP?
    if let method = class_getInstanceMethod(cls, failed) {
      previousFailed = unsafeBitCast(method_getImplementation(method), to: FailedIMP.self)
    }
    let onFailed: @convention(block) (AnyObject, UIApplication, NSError) -> Void = { obj, app, error in
      PushCenter.shared.didFail(error)
      previousFailed?(obj, failed, app, error)
    }
    replace(cls, failed, imp_implementationWithBlock(onFailed), "v@:@@")
  }

  private func replace(_ cls: AnyClass, _ sel: Selector, _ imp: IMP, _ types: String) {
    if !class_addMethod(cls, sel, imp, types), let method = class_getInstanceMethod(cls, sel) {
      method_setImplementation(method, imp)
    }
  }

  private static func isPush(_ notification: UNNotification) -> Bool {
    notification.request.trigger is UNPushNotificationTrigger
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter, willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    if PushCenter.isPush(notification) {
      if #available(iOS 14, *) {
        completionHandler([.banner, .list, .sound])
      } else {
        completionHandler([.alert, .sound])
      }
      return
    }
    if let forward,
      forward.responds(to: #selector(UNUserNotificationCenterDelegate.userNotificationCenter(_:willPresent:withCompletionHandler:)))
    {
      forward.userNotificationCenter?(center, willPresent: notification, withCompletionHandler: completionHandler)
    } else {
      completionHandler([])
    }
  }

  func userNotificationCenter(
    _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping () -> Void
  ) {
    if PushCenter.isPush(response.notification) {
      let info = response.notification.request.content.userInfo
      var tapped: [String: String] = [:]
      if let url = info["url"] as? String { tapped["url"] = url }
      if let id = info["id"] as? String { tapped["id"] = id }
      if response.actionIdentifier == UNNotificationDefaultActionIdentifier { opened = tapped }
      completionHandler()
      return
    }
    if let forward,
      forward.responds(to: #selector(UNUserNotificationCenterDelegate.userNotificationCenter(_:didReceive:withCompletionHandler:)))
    {
      forward.userNotificationCenter?(center, didReceive: response, withCompletionHandler: completionHandler)
    } else {
      completionHandler()
    }
  }
}
