import Foundation
import UserNotifications
// "Mac mini" notifier: macOS notifications with this app's icon instead of Script Editor's.
//   notify --title T [--subtitle S] [--body B] [--sound Submarine] [--image basecamp|file.png]
// --sound is a name from /System/Library/Sounds (copied into the app). --image is a picture
// bundled by render.swift (by project name) or a path; it shows as a thumbnail on the right.
var opts: [String: String] = [:]
var it = CommandLine.arguments.dropFirst().makeIterator()
while let k = it.next() { if k.hasPrefix("--"), let v = it.next() { opts[String(k.dropFirst(2))] = v } }

let center = UNUserNotificationCenter.current()
let done = DispatchSemaphore(value: 0)
center.requestAuthorization(options: [.alert, .sound]) { ok, err in
    guard ok else { FileHandle.standardError.write("notifications not allowed: \(err?.localizedDescription ?? "denied")\n".data(using: .utf8)!); exit(1) }
    let c = UNMutableNotificationContent()
    c.title = opts["title"] ?? "Mac mini"
    if let s = opts["subtitle"] { c.subtitle = s }
    c.body = opts["body"] ?? ""
    if let s = opts["sound"] { c.sound = UNNotificationSound(named: UNNotificationSoundName(s + ".aiff")) }
    if var img = opts["image"] {
        if !img.contains("/"), let p = Bundle.main.path(forResource: img, ofType: "png", inDirectory: "projects") { img = p }
        // The system moves attachment files, so hand it a copy.
        let tmp = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent(UUID().uuidString + ".png")
        if (try? FileManager.default.copyItem(at: URL(fileURLWithPath: img), to: tmp)) != nil,
           let a = try? UNNotificationAttachment(identifier: "image", url: tmp) { c.attachments = [a] }
    }
    c.threadIdentifier = opts["title"] ?? "mac-mini"   // groups each project's notifications
    center.add(UNNotificationRequest(identifier: UUID().uuidString, content: c, trigger: nil)) { e in
        if let e { FileHandle.standardError.write("\(e)\n".data(using: .utf8)!) }
        done.signal()
    }
}
if done.wait(timeout: .now() + 120) == .timedOut { exit(2) }
exit(0)
