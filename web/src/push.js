// The phone's side of phone alerts: what this browser can do, and turning alerts on and off for it.
// basecamp keeps the list of phones (cli/push_http.go); web/public/sw.js shows the alerts.

/** "iPhone", "iPad" or "Android phone", or null on anything else. An iPad says it is a Mac with a touch screen. */
export function phoneName({ userAgent, maxTouchPoints }) {
  if (/iPhone/.test(userAgent)) return "iPhone";
  if (/iPad/.test(userAgent) || (/Macintosh/.test(userAgent) && maxTouchPoints > 1)) return "iPad";
  return /Android/.test(userAgent) ? "Android phone" : null;
}

/**
 * What stands between this browser and alerts:
 * "other-device" (not a phone), "plain-address" (not https), "home-screen" (an iPhone or iPad only takes
 * alerts for a page on its Home Screen), "unsupported", "blocked" (refused in its settings) or "ready".
 */
export function phoneStep(win) {
  const name = phoneName(win.navigator);
  if (!name) return "other-device";
  if (!win.isSecureContext) return "plain-address";
  if (!("PushManager" in win && "Notification" in win && "serviceWorker" in win.navigator)) {
    return name === "Android phone" ? "unsupported" : "home-screen";
  }
  return win.Notification.permission === "denied" ? "blocked" : "ready";
}

/** The id basecamp gives a phone (phoneID in cli/push_store.go). */
export async function phoneId(endpoint) {
  const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(endpoint));
  return [...new Uint8Array(hash)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function currentSubscription() {
  await navigator.serviceWorker.register("/sw.js");
  const { pushManager } = await navigator.serviceWorker.ready;
  return { pushManager, subscription: await pushManager.getSubscription() };
}

/** This phone's id when its browser has alerts on, or null. */
export async function thisPhone() {
  const { subscription } = await currentSubscription();
  return subscription && phoneId(subscription.endpoint);
}

export async function turnOn(publicKey) {
  // First, because phones only ask right after a tap
  if ((await Notification.requestPermission()) !== "granted") {
    throw new Error("This phone didn't allow notifications.");
  }
  const { pushManager, subscription: old } = await currentSubscription();
  // Always a new one: an old one may be the one that stopped, or belong to an earlier key
  if (old) await old.unsubscribe();
  const subscription = await pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: publicKey,
  });
  await send("POST", "/api/push/phones", { name: phoneName(navigator), ...subscription.toJSON() });
  if (old) await removePhone(await phoneId(old.endpoint));
  return phoneId(subscription.endpoint);
}

export async function turnOff(id) {
  await removePhone(id);
  const { subscription } = await currentSubscription();
  await subscription?.unsubscribe();
}

export const removePhone = (id) => send("DELETE", `/api/push/phones/${id}`);

/** Sends a test to every phone: { sent, failed: [names] }. */
export async function sendTest() {
  const r = await send("POST", "/api/push/test");
  return r.json();
}

async function send(method, url, body) {
  const r = await fetch(url, {
    method,
    headers: { "X-Basecamp": "1", "Content-Type": "application/json" },
    body: body && JSON.stringify(body),
  });
  if (!r.ok) throw new Error(`That didn't work (basecamp answered ${r.status}). Try again.`);
  return r;
}
