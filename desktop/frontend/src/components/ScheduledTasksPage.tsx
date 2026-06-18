import { useCallback, useEffect, useState } from "react";
import { Clock, Plus, Trash2, ToggleLeft, ToggleRight, Pencil } from "lucide-react";
import { app } from "../lib/bridge";
import { useT } from "../lib/i18n";
import type { ScheduledTask } from "../lib/types";
import { ScheduledTaskEditModal } from "./ScheduledTaskEditModal";

interface Props {
  tabId: string;
}

export function ScheduledTasksPage({ tabId }: Props) {
  const t = useT();
  const [tasks, setTasks] = useState<ScheduledTask[]>([]);
  const [nextRun, setNextRun] = useState<string>("");
  const [loading, setLoading] = useState(true);
  const [editModal, setEditModal] = useState<ScheduledTask | null>(null);
  const [showNew, setShowNew] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [ts, nr] = await Promise.all([
        app.GetScheduledTasks(tabId),
        app.GetScheduledNextRun(tabId),
      ]);
      setTasks(ts);
      setNextRun(nr);
    } catch {
      setError("Failed to load tasks");
    } finally {
      setLoading(false);
    }
  }, [tabId]);

  useEffect(() => { void load(); }, [load]);

  // Periodic refresh
  useEffect(() => {
    const timer = setInterval(() => void load(), 10000);
    return () => clearInterval(timer);
  }, [load]);

  const toggle = async (task: ScheduledTask) => {
    try {
      await app.ToggleScheduledTask(task.id, !task.enabled);
      void load();
    } catch (e) {
      setError(String((e as Error)?.message ?? e));
    }
  };

  const del = async (task: ScheduledTask) => {
    try {
      await app.DeleteScheduledTask(task.id);
      void load();
    } catch (e) {
      setError(String((e as Error)?.message ?? e));
    }
  };

  const onSave = async () => {
    setEditModal(null);
    setShowNew(false);
    void load();
  };

  const formatNext = (iso: string) => {
    if (!iso) return "";
    const d = new Date(iso);
    const now = new Date();
    const diffMs = d.getTime() - now.getTime();
    if (diffMs < 0) return t("settings.tasks.now");
    const mins = Math.ceil(diffMs / 60000);
    if (mins < 60) return `${mins}m`;
    const hours = Math.floor(mins / 60);
    const rem = mins % 60;
    if (rem === 0) return `${hours}h`;
    return `${hours}h ${rem}m`;
  };

  const typeLabel = (type: string) => {
    switch (type) {
      case "interval": return t("settings.tasks.typeInterval");
      case "daily": return t("settings.tasks.typeDaily");
      case "once": return t("settings.tasks.typeOnce");
      default: return type;
    }
  };

  if (loading) return <div className="settings-manager__loading">{t("settings.tasks.loading")}</div>;

  return (
    <div className="settings-manager">
      <div className="settings-manager__toolbar">
        <span className="settings-manager__count">
          {tasks.filter(t => t.enabled).length} / {tasks.length} {t("settings.tasks.count")}
          {nextRun && ` · ${t("settings.tasks.next")}: ${formatNext(nextRun)}`}
        </span>
        <button className="chip chip--accent" onClick={() => setShowNew(true)} title={t("settings.tasks.add")}>
          <Plus size={14} /> {t("settings.tasks.add")}
        </button>
      </div>
      {error && <div className="banner banner--error">{error}</div>}
      {tasks.length === 0 ? (
        <p className="settings-manager__empty">{t("settings.tasks.noTasks")}</p>
      ) : (
        <div className="settings-manager__list">
          {tasks.map(task => (
            <div key={task.id} className={`settings-manager__item${!task.enabled ? " settings-manager__item--muted" : ""}`}>
              <div className="settings-manager__item-icon">
                <Clock size={16} />
              </div>
              <div className="settings-manager__item-body">
                <div className="settings-manager__item-title">{task.name}</div>
                <div className="settings-manager__item-meta">
                  {typeLabel(task.type)} · {task.pattern}
                  {task.enabled && <span> · {t("settings.tasks.next")}: {formatNext(task.nextRun)}</span>}
                  {task.lastRun && <span> · {t("settings.tasks.last")}: {new Date(task.lastRun).toLocaleTimeString()}</span>}
                </div>
                <div className="settings-manager__item-desc">{task.prompt}</div>
              </div>
              <div className="settings-manager__item-actions">
                <button className="chip" onClick={() => toggle(task)} title={task.enabled ? t("settings.tasks.disable") : t("settings.tasks.enable")}>
                  {task.enabled ? <ToggleRight size={16} /> : <ToggleLeft size={16} />}
                </button>
                <button className="chip" onClick={() => setEditModal(task)} title={t("settings.tasks.edit")}>
                  <Pencil size={14} />
                </button>
                <button className="chip chip--danger" onClick={() => del(task)} title={t("settings.tasks.delete")}>
                  <Trash2 size={14} />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}
      {showNew && <ScheduledTaskEditModal tabId={tabId} onClose={() => setShowNew(false)} onSaved={onSave} />}
      {editModal && <ScheduledTaskEditModal tabId={tabId} task={editModal} onClose={() => setEditModal(null)} onSaved={onSave} />}
    </div>
  );
}
