import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { PhoneAlertsBody } from "../PhoneAlerts";
import { phoneId, phoneName, phoneStep } from "../push";

const IPHONE = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1";
const ANDROID = "Mozilla/5.0 (Linux; Android 16) AppleWebKit/537.36 Chrome/140.0 Mobile Safari/537.36";
const MAC = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Safari/605.1.15";

const browser = (userAgent, { secure = true, push = true, permission = "default", touch = 0 } = {}) => ({
  isSecureContext: secure,
  navigator: { userAgent, maxTouchPoints: touch, ...(push && { serviceWorker: {} }) },
  ...(push && { PushManager: {}, Notification: { permission } }),
});

test("an iPad is told apart from a Mac by its touch screen", () => {
  expect(phoneName({ userAgent: MAC, maxTouchPoints: 5 })).toBe("iPad");
  expect(phoneName({ userAgent: MAC, maxTouchPoints: 0 })).toBeNull();
});

test("each phone gets the one step that is in its way", () => {
  expect(phoneStep(browser(MAC))).toBe("other-device");
  expect(phoneStep(browser(IPHONE, { secure: false, push: false }))).toBe("plain-address");
  expect(phoneStep(browser(IPHONE, { push: false }))).toBe("home-screen");
  expect(phoneStep(browser(ANDROID, { push: false }))).toBe("unsupported");
  expect(phoneStep(browser(IPHONE, { permission: "denied" }))).toBe("blocked");
  expect(phoneStep(browser(IPHONE))).toBe("ready");
});

test("a phone's id is the hash basecamp makes", async () => {
  expect(await phoneId("abc")).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
});

const phone = (id, extra) => ({
  id,
  name: "iPhone",
  addedAt: "2026-01-02T10:00:00Z",
  stopped: false,
  ...extra,
});
const html = (phones, props, address = "https://mac.example.ts.net") =>
  renderToStaticMarkup(
    <PhoneAlertsBody
      report={{ data: { phones, address }, error: null }}
      step="ready"
      here={null}
      {...props}
    />,
  );

test("the button to turn alerts on goes away once they are on, and comes back when they stopped", () => {
  expect(html([])).toContain("Turn on alerts");
  expect(html([])).not.toContain("Send test");
  const on = html([phone("a")], { here: "a" });
  expect(on).not.toContain("Turn on alerts");
  expect(on).toContain("This phone");
  expect(on).toContain("Send test");
  const stopped = html([phone("a", { stopped: true })], { here: "a" });
  expect(stopped).toContain("Turn on alerts");
  expect(stopped).toContain("Stopped getting alerts");
  expect(stopped).not.toContain("Turn off");
  expect(stopped).not.toContain("Send test");
});

test("a computer shows the secure address, or says there isn't one", () => {
  expect(html([], { step: "other-device" })).toContain('href="https://mac.example.ts.net/#alerts"');
  expect(html([], { step: "other-device" }, "")).toContain("doesn&#x27;t have one yet");
});
