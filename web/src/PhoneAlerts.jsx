import { useEffect, useState } from "react";
import { Bell } from "lucide-react";
import { Alert, Badge, CopyButton, ICON, PageHead, Section } from "./components";
import { phoneStep, removePhone, sendTest, thisPhone, turnOff, turnOn } from "./push";
import { useReport } from "./useReport";

// The Phone alerts page: turns alerts on for the phone it is open on, and lists the phones that get them.
// One setting for all of basecamp, whatever the alerts are about.

const day = (iso) =>
  new Date(iso).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });

function testMessage({ sent, failed }) {
  if (failed.length) return { tone: "error", text: `The test didn't reach ${failed.join(", ")}.` };
  return { tone: "success", text: `Test sent to ${sent === 1 ? "1 phone" : `${sent} phones`}.` };
}

function SecureAddress({ address, children }) {
  const page = `${address}/#alerts`;
  if (!address) {
    return <p>Phones only take alerts from a secure address, and basecamp doesn't have one yet.</p>;
  }
  return (
    <>
      <p>{children}</p>
      <p className="alerts-address">
        <a className="tap-link mono" href={page}>
          {page}
        </a>
      </p>
      <CopyButton text={page} label="Copy address" />
    </>
  );
}

/** What to do on this device to get alerts, or the button once nothing is in the way. */
function ThisDevice({ step, address, busy, onTurnOn }) {
  switch (step) {
    case "other-device":
      return <SecureAddress address={address}>Open this address on the phone:</SecureAddress>;
    case "plain-address":
      return (
        <SecureAddress address={address}>Open basecamp's secure address to turn alerts on:</SecureAddress>
      );
    case "home-screen":
      return (
        <ol className="alerts-steps">
          <li>In Safari, tap Share, then Add to Home Screen.</li>
          <li>Open basecamp from your Home Screen.</li>
          <li>In the menu, choose Phone alerts and turn them on.</li>
        </ol>
      );
    case "unsupported":
      return <p>This browser can't show alerts. Open basecamp in Chrome.</p>;
    case "blocked":
      return (
        <p>Notifications are blocked for basecamp. Allow them in this phone's settings, then come back.</p>
      );
    default:
      return (
        <button className="btn btn-primary interactive" aria-busy={busy} onClick={onTurnOn}>
          Turn on alerts
        </button>
      );
  }
}

function PhoneRow({ phone, here, busy, onRemove }) {
  const turnsOff = here && !phone.stopped;
  return (
    <li className="alerts-phone row">
      <div style={{ minWidth: 0 }}>
        <div className="item-name">
          {phone.name} {here && <Badge>This phone</Badge>}
        </div>
        <div className="weak tiny">
          {phone.stopped
            ? `Stopped getting alerts. Turn them on again${here ? "" : " on the phone"}.`
            : `Added ${day(phone.addedAt)}`}
        </div>
      </div>
      <button
        className="btn interactive"
        aria-busy={busy}
        aria-label={
          turnsOff ? "Turn off alerts on this phone" : `Remove ${phone.name}, added ${day(phone.addedAt)}`
        }
        onClick={onRemove}
      >
        {turnsOff ? "Turn off" : "Remove"}
      </button>
    </li>
  );
}

export function PhoneAlertsBody({ report, step, here, busy, message, onTurnOn, onRemove, onTest }) {
  const { data, error } = report;
  const phones = data?.phones || [];
  const on = phones.some((p) => p.id === here && !p.stopped);
  return (
    <div className="page">
      <PageHead
        title="Phone alerts"
        sub="Tells you on your phone when a new device joins your network."
        actions={
          phones.some((p) => !p.stopped) && (
            <button className="btn interactive" aria-busy={busy === "test"} onClick={onTest}>
              <Bell {...ICON} />
              Send test
            </button>
          )
        }
      />
      {error && <Alert tone="error">{error}</Alert>}
      {message && <Alert tone={message.tone}>{message.text}</Alert>}
      {data && (
        <div className="cl-col">
          {!on && (
            <Section title={step === "other-device" ? "Add a phone" : "This phone"}>
              <div className="alerts-setup">
                <ThisDevice step={step} address={data.address} busy={busy === "on"} onTurnOn={onTurnOn} />
              </div>
            </Section>
          )}
          <Section title="Phones" count={phones.length}>
            {phones.length === 0 && <div className="empty">No phones yet.</div>}
            <ul className="alerts-phones">
              {phones.map((p) => (
                <PhoneRow
                  key={p.id}
                  phone={p}
                  here={p.id === here}
                  busy={busy === p.id}
                  onRemove={() => onRemove(p.id)}
                />
              ))}
            </ul>
          </Section>
        </div>
      )}
    </div>
  );
}

export default function PhoneAlerts() {
  const report = useReport("/api/push");
  const [step, setStep] = useState(() => phoneStep(window));
  const [here, setHere] = useState(null); // this phone's id
  const [known, setKnown] = useState(step !== "ready"); // whether this phone has alerts on is known
  const [busy, setBusy] = useState(null); // "on", "test" or the id of the phone being removed
  const [message, setMessage] = useState(null);

  useEffect(() => {
    if (step !== "ready") return;
    thisPhone()
      .then(setHere, (err) => setMessage({ tone: "error", text: err.message }))
      .finally(() => setKnown(true));
    const enough = setTimeout(() => setKnown(true), 1500); // a phone that never answers still gets its page
    return () => clearTimeout(enough);
  }, [step]);

  const run = async (what, action) => {
    if (busy) return;
    setBusy(what);
    setMessage(null);
    try {
      setMessage((await action()) ?? null);
    } catch (err) {
      setMessage({ tone: "error", text: err.message });
    }
    setStep(phoneStep(window)); // the phone may have just refused
    await report.reload();
    setBusy(null);
  };

  return (
    <PhoneAlertsBody
      // Both answers first, or "This phone" shows for a moment on a phone that is already set up
      report={known ? report : { ...report, data: null }}
      step={step}
      here={here}
      busy={busy}
      message={message}
      onTurnOn={() =>
        run("on", async () => {
          setHere(await turnOn(report.data.publicKey));
        })
      }
      onRemove={(id) => run(id, () => (id === here ? turnOff(id) : removePhone(id)))}
      onTest={() => run("test", async () => testMessage(await sendTest()))}
    />
  );
}
