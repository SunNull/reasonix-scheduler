import { useState } from "react";
import { X } from "lucide-react";
import { app } from "../lib/bridge";
import { useT } from "../lib/i18n";
import type { ScheduledTask, TaskInput } from "../lib/types";

interface Props {
  tabId: string;
  task?: ScheduledTask;  // undefined = create mode
  onClose: () => void;
  onSaved: () => void;
}

export function ScheduledTaskEditModal({ tabId, task, onClose, onSaved }: Props) {
  const t = useT();
  const isEdit = Boolean(task);
  const [name, setName] = useState(task?.name ?? "");
  const [type, setType] = useState(task?.type ?? "interval");
  const [pattern, setPattern] = useState(task?.pattern ?? "10m");
  const [prompt, setPrompt] = useState(task?.prompt ?? "");
  const [enabled, setEnabled] = useState(task?.enabled ?? true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  const patternPlaceholder = () => {
    switch (type) {
      case "interval": return "10m / 1h / 30m";
      case "daily": return "09:00 / 17:30";
      case "once": return "2026-06-20 15:04";
      default: return "";
    }
  };

  const save = async () => {
    if (!name.trim()) { setError(t("settings.tasks.nameRequired")); return; }
    if (!prompt.trim()) { setError(t("settings.tasks.promptRequired")); return; }

    setSaving(true);
    setError("");
    try {
      const input: TaskInput = { id: task?.id, tabId, name: name.trim(), type, pattern: pattern.trim(), prompt: prompt.trim(), enabled };
      if (isEdit) {
        await app.UpdateScheduledTask(input);
      } else {
        await app.AddScheduledTask(input);
      }
      onSaved();
    } catch (e) {
      setError(String((e as Error)?.message ?? e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-overlay" onClick={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="modal">
        <div className="modal__header">
          <h3>{isEdit ? t("settings.tasks.edit") : t("settings.tasks.add")}</h3>
          <button className="modal__close" onClick={onClose}><X size={18} /></button>
        </div>
        <div className="modal__body">
          {error && <div className="banner banner--error">{error}</div>}
          <div className="settings-field settings-field--stacked">
            <label className="settings-field__label">{t("settings.tasks.name")}</label>
            <input className="input" value={name} onChange={e => setName(e.target.value)} placeholder={t("settings.tasks.namePlaceholder")} />
          </div>
          <div className="settings-field settings-field--stacked">
            <label className="settings-field__label">{t("settings.tasks.type")}</label>
            <select className="select" value={type} onChange={e => setType(e.target.value as "interval" | "daily" | "once")}>
              <option value="interval">{t("settings.tasks.typeInterval")}</option>
              <option value="daily">{t("settings.tasks.typeDaily")}</option>
              <option value="once">{t("settings.tasks.typeOnce")}</option>
            </select>
          </div>
          <div className="settings-field settings-field--stacked">
            <label className="settings-field__label">{t("settings.tasks.pattern")}</label>
            <input className="input" value={pattern} onChange={e => setPattern(e.target.value)} placeholder={patternPlaceholder()} />
          </div>
          <div className="settings-field settings-field--stacked">
            <label className="settings-field__label">{t("settings.tasks.prompt")}</label>
            <textarea className="textarea" rows={4} value={prompt} onChange={e => setPrompt(e.target.value)} placeholder={t("settings.tasks.promptHint")} />
          </div>
          <div className="settings-field">
            <label className="settings-field__label">{t("settings.tasks.enabled")}</label>
            <div className="settings-field__control">
              <input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} />
            </div>
          </div>
        </div>
        <div className="modal__footer">
          <button className="chip" onClick={onClose}>{t("settings.tasks.cancel")}</button>
          <button className="chip chip--accent" onClick={save} disabled={saving}>{saving ? t("settings.tasks.saving") : t("settings.tasks.save")}</button>
        </div>
      </div>
    </div>
  );
}
