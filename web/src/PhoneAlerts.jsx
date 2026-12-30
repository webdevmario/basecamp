import { useEffect, useState } from "react";
import { Alert, Badge, CopyButton, Modal } from "./components";
import { phoneStep, removePhone, sendTest, thisPhone, turnOff, turnOn } from "./push";
import { useReport } from "./useReport";

// The Phone alerts dialog on the Devices page: turns alerts on for the phone it is open on, and lists the
// phones that get them.

const day = (iso) =>
  new Date(iso).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });

function testMessage({ sent, failed }) {
  if (failed.length) return { tone: "error", text: `The test didn't reach ${failed.join(", ")}.` };
  return { tone: "success", text: `Test sent to ${sent === 1 ? "1 phone" : `${sent} phones`}.` };
}

function SecureAddress({ address, children }) {
  if (!address) {
    return <p>Phones only take alerts from a secure address, and basecamp doesn't have one yet.</p>;
  }
  return (
    <>
      <p>{children}</p>
      <p className="alerts-address">
        <a className="tap-link mono" href={address}>
          {address}
        </a>
      </p>
      <CopyButton text={address} label="Copy address" />
    </>
  );
}

/** What to do on this device to get alerts, or the button once nothing is in the way. */
function ThisDevice({ step, address, on, busy, onTurnOn }) {
  switch (step) {
    case "other-device":
      return <SecureAddress address={address}>To add a phone, open this address on it:</SecureAddress>;
    case "plain-address":
      return (
        <SecureAddress address={address}>Open basecamp's secure address to turn alerts on:</SecureAddress>
      );
    case "home-screen":
      return (
        <ol className="alerts-steps">
          <li>In Safari, tap Share, then Add to Home Screen.</li>
          <li>Open basecamp from your Home Screen.</li>
          <li>Come back to Phone alerts and turn them on.</li>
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
        !on && (
          <button className="btn btn-primary interactive" aria-busy={busy} onClick={onTurnOn}>
            Turn on alerts
          </button>
        )
      );
  }
}

function PhoneRow({ phone, here, busy, onRemove }) {
  const turnsOff = here && !phone.stopped;
  return (
    <li className="alerts-phone">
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
    <div className="modal-body alerts-body">
      {error && <Alert tone="error">{error}</Alert>}
      {message && <Alert tone={message.tone}>{message.text}</Alert>}
      <p className="weak">Tells you on your phone when a new device joins your network.</p>
      {data && (
        <div>
          <ThisDevice step={step} address={data.address} on={on} busy={busy === "on"} onTurnOn={onTurnOn} />
        </div>
      )}
      {phones.length > 0 && (
        <div>
          <h3 className="label">Phones</h3>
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
          {phones.some((p) => !p.stopped) && (
            <button className="btn interactive" aria-busy={busy === "test"} onClick={onTest}>
              Send test
            </button>
          )}
        </div>
      )}
    </div>
  );
}

export default function PhoneAlerts({ onClose }) {
  const report = useReport("/api/push");
  const [step, setStep] = useState(() => phoneStep(window));
  const [here, setHere] = useState(null); // this phone's id
  const [busy, setBusy] = useState(null); // "on", "test" or the id of the phone being removed
  const [message, setMessage] = useState(null);

  useEffect(() => {
    if (step !== "ready") return;
    thisPhone().then(setHere, (err) => setMessage({ tone: "error", text: err.message }));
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
    <Modal title="Phone alerts" onClose={onClose}>
      <PhoneAlertsBody
        report={report}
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
    </Modal>
  );
}
