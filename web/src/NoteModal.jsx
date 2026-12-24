import React, { useState, useRef, useId } from "react";
import { Modal } from "./components";

export default function NoteModal({ item, userNote, onClose, onSave }) {
  const [val, setVal] = useState(userNote || "");
  const ref = useRef(null);
  const id = useId();
  if (!item) return null;

  return (
    <Modal title={item.name} subtitle={item.detail} onClose={onClose} initialFocus={ref}>
      <div className="modal-body">
        {item.systemNote && (
          <div style={{ marginBottom: "1.5rem" }}>
            <div className="eyebrow" style={{ marginBottom: "0.25rem" }}>
              From the scan
            </div>
            <p className="weak" style={{ lineHeight: 1.5 }}>
              {item.systemNote}
            </p>
          </div>
        )}

        <label className="label" htmlFor={id}>
          Your note
        </label>
        <p className="hint">Reminders, alternatives to try, why it's installed. Saved for every device.</p>
        <textarea
          id={id}
          ref={ref}
          className="input"
          value={val}
          onChange={(e) => setVal(e.target.value)}
          style={{ width: "100%", minHeight: "8rem", marginBottom: "1.5rem" }}
        />

        <div className="button-row">
          <button
            className="btn btn-primary interactive"
            onClick={() => {
              onSave(val);
              onClose();
            }}
          >
            Save note
          </button>
          <button className="btn interactive" onClick={onClose}>
            Cancel
          </button>
        </div>
      </div>
    </Modal>
  );
}
