import { useEffect, useState } from 'react';
import { GetConfig, SaveConfig, GetDBPath, ChooseDirectory, GetBackupStatus, TriggerBackupNow, LoadTemplates, SaveTemplates, GetVersion, GetDocReminderSettings, SaveDocReminderSettings, GetIdleLockMinutes, SaveIdleLockMinutes, GetPublicKeyInfo, ExportPublicKey } from '../../wailsjs/go/app/App';
import { config, backup } from '../../wailsjs/go/models';
import { CONFIG_SAVED_EVENT } from '../utils/configEvents';
import ErrorMessage from '../components/ErrorMessage';
import DBLocationDialog from '../components/DBLocationDialog';
import { useAuth } from '../context/AuthContext';
import { hasEmptyPlaceholder } from '../utils/placeholders';

const TPL_INPUT = 'w-full px-3 py-1.5 bg-gray-700 border border-gray-600 rounded text-sm text-gray-200 focus:outline-none focus:border-blue-500 placeholder-gray-500';

function TemplateEditor({
    template,
    onChange,
    onSave,
    onCancel,
}: {
    template: TaskTemplate;
    onChange: (t: TaskTemplate) => void;
    onSave: () => void;
    onCancel: () => void;
}) {
    const updateTask = (idx: number, field: keyof TemplateTask, value: string) => {
        const tasks = template.tasks.map((t, i) => i === idx ? { ...t, [field]: value } : t);
        onChange({ ...template, tasks });
    };
    const addTask = () => onChange({ ...template, tasks: [...template.tasks, { title: '', description: '' }] });
    const removeTask = (idx: number) => onChange({ ...template, tasks: template.tasks.filter((_, i) => i !== idx) });

    return (
        <div className="border border-gray-600 rounded-lg p-3 space-y-3 bg-gray-750">
            <div>
                <label className="block text-xs text-gray-400 mb-1">Template Name</label>
                <input
                    type="text"
                    value={template.name}
                    onChange={(e) => onChange({ ...template, name: e.target.value })}
                    placeholder="e.g. Hard Drive Imaging"
                    className={TPL_INPUT}
                    autoFocus
                />
            </div>
            <div className="space-y-2">
                <label className="block text-xs text-gray-400">Tasks</label>
                <p className="text-xs text-gray-500">Use {'{{NAME}}'} for values you fill in when applying the template.</p>
                {template.tasks.map((task, idx) => (
                    <div key={idx} className="flex gap-2 items-start">
                        <div className="flex-1 space-y-1">
                            <input
                                type="text"
                                value={task.title}
                                onChange={(e) => updateTask(idx, 'title', e.target.value)}
                                placeholder="Task title"
                                className={TPL_INPUT}
                            />
                            <input
                                type="text"
                                value={task.description}
                                onChange={(e) => updateTask(idx, 'description', e.target.value)}
                                placeholder="Description (optional)"
                                className={TPL_INPUT}
                            />
                        </div>
                        <button
                            onClick={() => removeTask(idx)}
                            className="mt-1 text-gray-500 hover:text-red-400 transition-colors text-xs"
                            title="Remove task"
                        >
                            <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" strokeWidth={2} stroke="currentColor">
                                <path strokeLinecap="round" strokeLinejoin="round" d="M6 18L18 6M6 6l12 12" />
                            </svg>
                        </button>
                    </div>
                ))}
                <button
                    onClick={addTask}
                    className="text-xs text-blue-400 hover:text-blue-300 transition-colors"
                >
                    + Add Task
                </button>
            </div>
            <div className="flex gap-2">
                <button
                    onClick={onSave}
                    className="px-3 py-1.5 text-xs bg-blue-600 hover:bg-blue-700 text-white rounded transition-colors"
                >
                    Save Template
                </button>
                <button
                    onClick={onCancel}
                    className="px-3 py-1.5 text-xs border border-gray-600 hover:border-gray-400 text-gray-400 hover:text-gray-200 rounded transition-colors"
                >
                    Cancel
                </button>
            </div>
        </div>
    );
}

interface TemplateTask {
    title: string;
    description: string;
}

interface TaskTemplate {
    name: string;
    tasks: TemplateTask[];
}

function emptyTemplate(): TaskTemplate {
    return { name: '', tasks: [{ title: '', description: '' }] };
}

// Mirrors config.ValidateTemplates for the template being saved so the
// examiner sees problems before the round trip. Task numbers count from 1.
function validateTemplate(tpl: TaskTemplate, all: TaskTemplate[], editingIndex: number | null): string {
    const name = tpl.name.trim();
    if (!name) return 'Template name is required.';
    const key = name.toLowerCase();
    const clash = all.find((t, i) => i !== editingIndex && t.name.trim().toLowerCase() === key);
    if (clash) return `A template named "${clash.name}" already exists. Template names must be unique (ignoring case).`;
    for (let i = 0; i < tpl.tasks.length; i++) {
        const task = tpl.tasks[i];
        if (!task.title.trim()) return `Task ${i + 1} has a blank title.`;
        if (hasEmptyPlaceholder(task.title)) return `Task ${i + 1} title contains an empty placeholder. Put a name inside the braces, e.g. {{HOST}}.`;
        if (hasEmptyPlaceholder(task.description)) return `Task ${i + 1} description contains an empty placeholder. Put a name inside the braces, e.g. {{HOST}}.`;
    }
    return '';
}

interface SettingsPageProps {
    onClose: () => void;
}

export default function SettingsPage({ onClose }: SettingsPageProps) {
    const { resetToLogin } = useAuth();
    const [cfg, setCfg] = useState<config.Config | null>(null);
    const [initialCfg, setInitialCfg] = useState<config.Config | null>(null);
    const [dbPath, setDbPath] = useState('');
    const [savedMsg, setSavedMsg] = useState('');
    const [error, setError] = useState('');
    const [showDBDialog, setShowDBDialog] = useState(false);
    const [backupStatus, setBackupStatus] = useState<backup.Status | null>(null);
    const [backupMsg, setBackupMsg] = useState<{ type: 'success' | 'error'; text: string } | null>(null);
    const [appVersion, setAppVersion] = useState('');

    // Templates state
    const [templates, setTemplates] = useState<TaskTemplate[]>([]);
    const [editingTemplate, setEditingTemplate] = useState<TaskTemplate | null>(null);
    const [editingIndex, setEditingIndex] = useState<number | null>(null);
    const [confirmDeleteTpl, setConfirmDeleteTpl] = useState<number | null>(null);
    const [tplError, setTplError] = useState('');

    // Doc reminder state
    const [reminderEnabled, setReminderEnabled] = useState(false);
    const [reminderInterval, setReminderInterval] = useState(30);
    const [initialReminderEnabled, setInitialReminderEnabled] = useState(false);
    const [initialReminderInterval, setInitialReminderInterval] = useState(30);
    const [reminderSavedMsg, setReminderSavedMsg] = useState('');
    const [reminderError, setReminderError] = useState('');

    // Idle lock state. Saved by its own binding, like the reminder.
    const [idleMinutes, setIdleMinutes] = useState(15);
    const [initialIdleMinutes, setInitialIdleMinutes] = useState(15);
    const [idleSavedMsg, setIdleSavedMsg] = useState('');
    const [idleError, setIdleError] = useState('');

    // Signing key. Loaded by itself so a failure here cannot blank the page.
    const [keyFingerprint, setKeyFingerprint] = useState('');
    const [keyMsg, setKeyMsg] = useState('');
    const [keyError, setKeyError] = useState('');
    const [keyExporting, setKeyExporting] = useState(false);

    useEffect(() => {
        GetPublicKeyInfo()
            .then((info) => setKeyFingerprint(info.display))
            .catch((err: unknown) => setKeyError(String(err)));
    }, []);

    const handleExportKey = async () => {
        setKeyMsg('');
        setKeyError('');
        setKeyExporting(true);
        try {
            const path = await ExportPublicKey();
            if (path) setKeyMsg(`Saved to ${path}`);
        } catch (err: unknown) {
            setKeyError(String(err));
        } finally {
            setKeyExporting(false);
        }
    };

    const isDirty = cfg !== null && initialCfg !== null && (
        cfg.backup_enabled !== initialCfg.backup_enabled ||
        cfg.backup_dest_path !== initialCfg.backup_dest_path ||
        cfg.backup_interval_hours !== initialCfg.backup_interval_hours ||
        cfg.backup_keep_count !== initialCfg.backup_keep_count ||
        cfg.timeline_allow_offsets !== initialCfg.timeline_allow_offsets
    );

    const isReminderDirty = reminderEnabled !== initialReminderEnabled || reminderInterval !== initialReminderInterval;

    const isIdleDirty = idleMinutes !== initialIdleMinutes;

    const hasUnsavedChanges = isDirty || isReminderDirty || isIdleDirty;

    useEffect(() => {
        Promise.all([GetConfig(), GetDBPath(), GetBackupStatus(), LoadTemplates(), GetVersion(), GetDocReminderSettings(), GetIdleLockMinutes()])
            .then(([c, p, bs, tpls, ver, rem, idle]) => {
                setCfg(c);
                setInitialCfg(c);
                setDbPath(p);
                setBackupStatus(bs);
                setAppVersion(ver);
                setTemplates((tpls || []).map((t: config.TaskTemplate) => ({
                    name: t.name,
                    tasks: (t.tasks || []).map((tt: config.TemplateTask) => ({ title: tt.title, description: tt.description })),
                })));
                setReminderEnabled(rem.enabled);
                setReminderInterval(rem.intervalMinutes);
                setInitialReminderEnabled(rem.enabled);
                setInitialReminderInterval(rem.intervalMinutes);
                setIdleMinutes(idle);
                setInitialIdleMinutes(idle);
            })
            .catch((err: unknown) => setError(String(err)));
    }, []);

    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            if (e.key === 'Escape') onClose();
        };
        document.addEventListener('keydown', handleKeyDown);
        return () => document.removeEventListener('keydown', handleKeyDown);
    }, [onClose]);

    const handleBackdropClick = (e: React.MouseEvent<HTMLDivElement>) => {
        if (e.target === e.currentTarget && !hasUnsavedChanges) {
            onClose();
        }
    };

    const handleSave = async () => {
        if (!cfg) return;
        try {
            await SaveConfig(cfg);
            setInitialCfg(cfg);
            window.dispatchEvent(new Event(CONFIG_SAVED_EVENT));
            setSavedMsg('Saved');
            setTimeout(() => setSavedMsg(''), 2000);
        } catch (err: unknown) {
            setError(String(err));
        }
    };

    const handleSaveReminder = async () => {
        setReminderError('');
        try {
            await SaveDocReminderSettings(reminderEnabled, reminderInterval);
            setInitialReminderEnabled(reminderEnabled);
            setInitialReminderInterval(reminderInterval);
            setReminderSavedMsg('Saved');
            setTimeout(() => setReminderSavedMsg(''), 2000);
        } catch (err: unknown) {
            setReminderError(String(err));
        }
    };

    const handleSaveIdle = async () => {
        setIdleError('');
        try {
            await SaveIdleLockMinutes(idleMinutes);
            setInitialIdleMinutes(idleMinutes);
            setIdleSavedMsg('Saved');
            setTimeout(() => setIdleSavedMsg(''), 2000);
        } catch (err: unknown) {
            setIdleError(String(err));
        }
    };

    const handleBrowseBackupDest = async () => {
        try {
            const dir = await ChooseDirectory();
            if (dir && cfg) {
                setCfg({ ...cfg, backup_dest_path: dir });
            }
        } catch (err: unknown) {
            setError(String(err));
        }
    };

    const updateCfg = (patch: Partial<config.Config>) => {
        if (cfg) setCfg({ ...cfg, ...patch });
    };

    // Returns true on success. Backend validation messages are shown as-is.
    const saveTemplates = async (updated: TaskTemplate[]): Promise<boolean> => {
        try {
            await SaveTemplates(updated as config.TaskTemplate[]);
            setTemplates(updated);
            setTplError('');
            return true;
        } catch (err: unknown) {
            setTplError(String(err));
            return false;
        }
    };

    const handleSaveTemplate = async () => {
        if (!editingTemplate) return;
        const validationError = validateTemplate(editingTemplate, templates, editingIndex);
        if (validationError) { setTplError(validationError); return; }
        const updated = [...templates];
        if (editingIndex === null) {
            updated.push({ ...editingTemplate, name: editingTemplate.name.trim() });
        } else {
            updated[editingIndex] = { ...editingTemplate, name: editingTemplate.name.trim() };
        }
        // Keep the editor open on failure so the examiner does not lose edits.
        if (!(await saveTemplates(updated))) return;
        setEditingTemplate(null);
        setEditingIndex(null);
    };

    const handleDeleteTemplate = async (idx: number) => {
        const updated = templates.filter((_, i) => i !== idx);
        await saveTemplates(updated);
        setConfirmDeleteTpl(null);
    };

    if (!cfg) {
        return (
            <div className="fixed inset-0 z-50 flex items-center justify-center" style={{ backgroundColor: 'rgba(0,0,0,0.6)' }}>
                <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-400" />
            </div>
        );
    }

    return (
        <div
            className="fixed inset-0 z-50 flex items-center justify-center"
            style={{ backgroundColor: 'rgba(0,0,0,0.6)' }}
            onClick={handleBackdropClick}
        >
            <div className="relative bg-[var(--bg-primary)] w-full max-w-2xl mx-4 rounded-xl shadow-2xl max-h-[90vh] flex flex-col">
                {/* Header */}
                <div className="flex items-center justify-between px-6 pt-6 pb-4 border-b border-[var(--border-color)] shrink-0">
                    <h1 className="text-2xl font-bold text-gray-100">Settings</h1>
                    <button
                        onClick={onClose}
                        className="text-gray-400 hover:text-gray-200 transition-colors"
                        aria-label="Close settings"
                    >
                        <svg className="w-5 h-5" fill="none" viewBox="0 0 24 24" strokeWidth={2} stroke="currentColor">
                            <path strokeLinecap="round" strokeLinejoin="round" d="M6 18L18 6M6 6l12 12" />
                        </svg>
                    </button>
                </div>

                {/* Scrollable content */}
                <div className="overflow-y-auto px-6 py-6 space-y-0">
                    <ErrorMessage message={error} onDismiss={() => setError('')} />

                    {/* Database */}
                    <section className="mb-8">
                        <h2 className="text-sm font-semibold text-gray-400 uppercase tracking-wider mb-4">Database</h2>
                        <div className="bg-gray-800 border border-gray-700 rounded-lg p-4 space-y-3">
                            <div>
                                <p className="text-xs text-gray-400 mb-1">Current database path</p>
                                <p className="text-sm text-gray-300 font-mono break-all">{dbPath}</p>
                            </div>
                            <button
                                onClick={() => setShowDBDialog(true)}
                                className="text-sm text-blue-400 hover:text-blue-300 transition-colors"
                            >
                                Change Location...
                            </button>
                        </div>
                    </section>

                    {/* Backup */}
                    <section className="mb-8">
                        <h2 className="text-sm font-semibold text-gray-400 uppercase tracking-wider mb-4">Backup</h2>
                        <div className="bg-gray-800 border border-gray-700 rounded-lg p-4 space-y-4">
                            <label className="flex items-center gap-3 cursor-pointer">
                                <input
                                    type="checkbox"
                                    checked={cfg.backup_enabled}
                                    onChange={(e) => updateCfg({ backup_enabled: e.target.checked })}
                                    className="rounded"
                                />
                                <span className="text-sm text-gray-200">Enable automated backups</span>
                            </label>

                            <div>
                                <label className="block text-xs text-gray-400 mb-1">Backup destination</label>
                                <div className="flex gap-2">
                                    <input
                                        type="text"
                                        value={cfg.backup_dest_path}
                                        onChange={(e) => updateCfg({ backup_dest_path: e.target.value })}
                                        placeholder="Select a directory..."
                                        className="flex-1 px-3 py-1.5 bg-gray-700 border border-gray-600 rounded text-sm text-gray-200 focus:outline-none focus:border-blue-500"
                                    />
                                    <button
                                        onClick={handleBrowseBackupDest}
                                        className="px-3 py-1.5 bg-gray-700 hover:bg-gray-600 border border-gray-600 rounded text-sm text-gray-200 transition-colors"
                                    >
                                        Browse
                                    </button>
                                </div>
                            </div>

                            <div className="grid grid-cols-2 gap-4">
                                <div>
                                    <label className="block text-xs text-gray-400 mb-1">Interval (hours)</label>
                                    <input
                                        type="number"
                                        min={1}
                                        max={168}
                                        value={cfg.backup_interval_hours}
                                        onChange={(e) => updateCfg({ backup_interval_hours: Math.min(168, Math.max(1, Number(e.target.value))) })}
                                        className="w-full px-3 py-1.5 bg-gray-700 border border-gray-600 rounded text-sm text-gray-200 focus:outline-none focus:border-blue-500"
                                    />
                                </div>
                                <div>
                                    <label className="block text-xs text-gray-400 mb-1">Backups to keep</label>
                                    <input
                                        type="number"
                                        min={1}
                                        max={100}
                                        value={cfg.backup_keep_count}
                                        onChange={(e) => updateCfg({ backup_keep_count: Math.min(100, Math.max(1, Number(e.target.value))) })}
                                        className="w-full px-3 py-1.5 bg-gray-700 border border-gray-600 rounded text-sm text-gray-200 focus:outline-none focus:border-blue-500"
                                    />
                                </div>
                            </div>

                            <div className="pt-1 border-t border-gray-700 space-y-2">
                                <div className="flex items-center justify-between">
                                    <div>
                                        <p className="text-xs text-gray-400">
                                            Last backup:
                                            <span className={`ml-1 ${backupStatus?.last_backup_status === 'success' ? 'text-green-400' : backupStatus?.last_backup_status === 'failed' ? 'text-red-400' : 'text-gray-500'}`}>
                                                {backupStatus ? (backupStatus.last_backup_status === 'never' ? 'Never' : backupStatus.last_backup_status) : '...'}
                                            </span>
                                        </p>
                                        {backupStatus?.last_backup_time && (
                                            <p className="text-xs text-gray-500">{new Date(backupStatus.last_backup_time).toLocaleString()}</p>
                                        )}
                                    </div>
                                    <button
                                        onClick={async () => {
                                            setBackupMsg(null);
                                            if (isDirty) {
                                                setBackupMsg({ type: 'error', text: 'Save changes first' });
                                                return;
                                            }
                                            try {
                                                await TriggerBackupNow();
                                                const bs = await GetBackupStatus();
                                                setBackupStatus(bs);
                                                setBackupMsg({ type: 'success', text: 'Backup complete' });
                                                setTimeout(() => setBackupMsg(null), 3000);
                                            } catch (err: unknown) {
                                                setBackupMsg({ type: 'error', text: String(err) });
                                            }
                                        }}
                                        className="text-xs text-blue-400 hover:text-blue-300 transition-colors"
                                    >
                                        Back up now
                                    </button>
                                </div>
                                {backupMsg && (
                                    <p className={`text-xs ${backupMsg.type === 'success' ? 'text-green-400' : 'text-red-400'}`}>
                                        {backupMsg.text}
                                    </p>
                                )}
                            </div>
                        </div>
                    </section>

                    {/* Templates */}
                    <section className="mb-8">
                        <h2 className="text-sm font-semibold text-gray-400 uppercase tracking-wider mb-4">Templates</h2>
                        <div className="bg-gray-800 border border-gray-700 rounded-lg p-4 space-y-3">
                            {tplError && (
                                <p className="text-xs text-red-400">{tplError}</p>
                            )}
                            {templates.length === 0 && !editingTemplate && (
                                <p className="text-sm text-gray-500">No templates yet.</p>
                            )}
                            {templates.map((tpl, idx) => (
                                <div key={idx}>
                                    {confirmDeleteTpl === idx ? (
                                        <div className="flex items-center gap-3 py-1">
                                            <span className="text-sm text-red-300">Delete "{tpl.name}"? Tasks already added to cases will not be affected.</span>
                                            <button
                                                onClick={() => handleDeleteTemplate(idx)}
                                                className="text-xs bg-red-700 hover:bg-red-600 text-white px-3 py-1 rounded transition-colors"
                                            >
                                                Delete
                                            </button>
                                            <button
                                                onClick={() => setConfirmDeleteTpl(null)}
                                                className="text-xs text-gray-400 hover:text-gray-200 px-3 py-1 rounded border border-gray-600 transition-colors"
                                            >
                                                Cancel
                                            </button>
                                        </div>
                                    ) : editingIndex === idx && editingTemplate ? (
                                        <TemplateEditor
                                            template={editingTemplate}
                                            onChange={setEditingTemplate}
                                            onSave={handleSaveTemplate}
                                            onCancel={() => { setEditingTemplate(null); setEditingIndex(null); setTplError(''); }}
                                        />
                                    ) : (
                                        <div className="flex items-center justify-between py-1">
                                            <span className="text-sm text-gray-200">{tpl.name} <span className="text-xs text-gray-500">({tpl.tasks.length} task{tpl.tasks.length !== 1 ? 's' : ''})</span></span>
                                            <div className="flex gap-3">
                                                <button
                                                    onClick={() => { setEditingTemplate({ ...tpl, tasks: tpl.tasks.map((t) => ({ ...t })) }); setEditingIndex(idx); setTplError(''); }}
                                                    className="text-xs text-blue-400 hover:text-blue-300 transition-colors"
                                                >
                                                    Edit
                                                </button>
                                                <button
                                                    onClick={() => setConfirmDeleteTpl(idx)}
                                                    className="text-xs text-gray-500 hover:text-red-400 transition-colors"
                                                >
                                                    Delete
                                                </button>
                                            </div>
                                        </div>
                                    )}
                                </div>
                            ))}

                            {editingIndex === null && editingTemplate ? (
                                <TemplateEditor
                                    template={editingTemplate}
                                    onChange={setEditingTemplate}
                                    onSave={handleSaveTemplate}
                                    onCancel={() => { setEditingTemplate(null); setTplError(''); }}
                                />
                            ) : (
                                !editingTemplate && (
                                    <button
                                        onClick={() => { setEditingTemplate(emptyTemplate()); setEditingIndex(null); setTplError(''); }}
                                        className="text-sm text-blue-400 hover:text-blue-300 transition-colors"
                                    >
                                        + New Template
                                    </button>
                                )
                            )}
                        </div>
                    </section>

                    {/* Documentation Reminder */}
                    <section className="mb-8">
                        <h2 className="text-sm font-semibold text-gray-400 uppercase tracking-wider mb-4">Documentation Reminder</h2>
                        <div className="bg-gray-800 border border-gray-700 rounded-lg p-4 space-y-4">
                            <label className="flex items-center gap-3 cursor-pointer">
                                <input
                                    type="checkbox"
                                    checked={reminderEnabled}
                                    onChange={(e) => setReminderEnabled(e.target.checked)}
                                    className="rounded"
                                />
                                <span className="text-sm text-gray-200">Enable documentation reminders</span>
                            </label>

                            <div>
                                <label className="block text-xs text-gray-400 mb-1">Reminder interval (minutes)</label>
                                <input
                                    type="number"
                                    min={1}
                                    value={reminderInterval}
                                    onChange={(e) => setReminderInterval(Math.max(1, Number(e.target.value)))}
                                    className="w-32 px-3 py-1.5 bg-gray-700 border border-gray-600 rounded text-sm text-gray-200 focus:outline-none focus:border-blue-500"
                                />
                                {reminderInterval < 30 && (
                                    <p className="mt-1.5 text-xs text-amber-500">
                                        Intervals below 30 minutes may cause frequent partial reset notifications.
                                    </p>
                                )}
                            </div>

                            {reminderError && (
                                <p className="text-xs text-red-400">{reminderError}</p>
                            )}

                            <div className="flex items-center gap-4 pt-1">
                                <button
                                    onClick={handleSaveReminder}
                                    className="px-4 py-1.5 bg-blue-600 hover:bg-blue-700 text-white rounded transition-colors text-sm"
                                >
                                    Save
                                </button>
                                {isReminderDirty && !reminderSavedMsg && (
                                    <span className="text-sm text-amber-400 flex items-center gap-1.5">
                                        <span className="w-2 h-2 rounded-full bg-amber-400 inline-block" />
                                        Unsaved changes
                                    </span>
                                )}
                                {reminderSavedMsg && (
                                    <span className="text-sm text-green-400 flex items-center gap-1">
                                        <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" strokeWidth={2.5} stroke="currentColor">
                                            <path strokeLinecap="round" strokeLinejoin="round" d="M4.5 12.75l6 6 9-13.5" />
                                        </svg>
                                        {reminderSavedMsg}
                                    </span>
                                )}
                            </div>
                        </div>
                    </section>

                    {/* Security */}
                    <section className="mb-8">
                        <h2 className="text-sm font-semibold text-gray-400 uppercase tracking-wider mb-4">Security</h2>
                        <div className="bg-gray-800 border border-gray-700 rounded-lg p-4 space-y-4">
                            <div>
                                <label htmlFor="idle-lock-minutes" className="block text-xs text-gray-400 mb-1">Lock after idle (minutes, 0 for never)</label>
                                <input
                                    id="idle-lock-minutes"
                                    type="number"
                                    min={0}
                                    max={1440}
                                    value={idleMinutes}
                                    onChange={(e) => setIdleMinutes(Math.min(1440, Math.max(0, Math.floor(Number(e.target.value)) || 0)))}
                                    className="w-32 px-3 py-1.5 bg-gray-700 border border-gray-600 rounded text-sm text-gray-200 focus:outline-none focus:border-blue-500"
                                />
                                <p className="mt-1.5 text-xs text-gray-400">
                                    With no keyboard or mouse input in the app for this long, the app locks and asks for your login again.
                                    Unsaved note text is kept as an encrypted draft. File &gt; Lock App locks at once.
                                </p>
                                {idleMinutes === 0 && (
                                    <p className="mt-1.5 text-xs text-amber-500">
                                        The app will stay unlocked until you lock or quit it.
                                    </p>
                                )}
                            </div>

                            {idleError && (
                                <p className="text-xs text-red-400">{idleError}</p>
                            )}

                            <div className="flex items-center gap-4 pt-1">
                                <button
                                    onClick={handleSaveIdle}
                                    className="px-4 py-1.5 bg-blue-600 hover:bg-blue-700 text-white rounded transition-colors text-sm"
                                >
                                    Save
                                </button>
                                {isIdleDirty && !idleSavedMsg && (
                                    <span className="text-sm text-amber-400 flex items-center gap-1.5">
                                        <span className="w-2 h-2 rounded-full bg-amber-400 inline-block" />
                                        Unsaved changes
                                    </span>
                                )}
                                {idleSavedMsg && (
                                    <span className="text-sm text-green-400">{idleSavedMsg}</span>
                                )}
                            </div>

                            <div className="border-t border-gray-700 pt-4">
                                <h3 className="text-sm text-gray-200 mb-1">Signing key</h3>
                                <p className="text-xs text-gray-400 mb-2">
                                    Every note you commit is signed with your key. To let someone check a case export, give them your
                                    public key file, and give it to them separately from the export (a different message, or in person).
                                    The file holds your public key only. It cannot be used to sign or to read anything.
                                </p>
                                <label htmlFor="key-fingerprint" className="block text-xs text-gray-400 mb-1">Key fingerprint (SHA-256)</label>
                                <output
                                    id="key-fingerprint"
                                    className="block px-3 py-1.5 bg-gray-700 border border-gray-600 rounded text-xs text-gray-200 font-mono break-words select-text"
                                >
                                    {keyFingerprint || 'Not available'}
                                </output>
                                <p className="mt-1.5 text-xs text-gray-400">
                                    The same fingerprint is printed in the PDF report and in each case export. Read it to the recipient by
                                    phone, or show it in person, so they can confirm the key file they hold is yours.
                                </p>
                                <div className="flex items-center gap-4 pt-3">
                                    <button
                                        onClick={handleExportKey}
                                        disabled={keyExporting || !keyFingerprint}
                                        className="px-4 py-1.5 bg-gray-700 hover:bg-gray-600 disabled:opacity-50 text-gray-200 rounded transition-colors text-sm"
                                    >
                                        Export Public Key...
                                    </button>
                                    {keyMsg && <span className="text-sm text-green-400 break-all">{keyMsg}</span>}
                                </div>
                                {keyError && <p className="mt-2 text-xs text-red-400">{keyError}</p>}
                            </div>
                        </div>
                    </section>

                    {/* Timeline */}
                    <section className="mb-8">
                        <h2 className="text-sm font-semibold text-gray-400 uppercase tracking-wider mb-4">Timeline</h2>
                        <div className="bg-gray-800 border border-gray-700 rounded-lg p-4">
                            <label className="flex items-center gap-3 cursor-pointer">
                                <input
                                    type="checkbox"
                                    checked={cfg.timeline_allow_offsets}
                                    onChange={(e) => updateCfg({ timeline_allow_offsets: e.target.checked })}
                                    className="rounded"
                                />
                                <span className="text-sm text-gray-200">Allow UTC offsets in timeline timestamps</span>
                            </label>
                            <p className="mt-2 text-xs text-gray-500">
                                Off: timestamps must be entered in UTC (ending in Z). On: offsets such as -05:00 are accepted, converted to UTC, and the original is kept as 'Entered as'.
                            </p>
                        </div>
                    </section>

                    {/* About */}
                    <section className="mb-8">
                        <h2 className="text-sm font-semibold text-gray-400 uppercase tracking-wider mb-4">About</h2>
                        <div className="bg-gray-800 border border-gray-700 rounded-lg p-4">
                            <p className="text-sm text-gray-300">dfnotes-go <span className="text-gray-500">v{appVersion}</span></p>
                            <p className="text-sm text-gray-400 mt-1">Digital Forensic Notebook</p>
                        </div>
                    </section>

                    {/* Save */}
                    <div className="flex items-center gap-4 pb-2">
                        <button
                            onClick={handleSave}
                            className="px-6 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded transition-colors text-sm font-medium"
                        >
                            Save
                        </button>
                        {isDirty && !savedMsg && (
                            <span className="text-sm text-amber-400 flex items-center gap-1.5">
                                <span className="w-2 h-2 rounded-full bg-amber-400 inline-block" />
                                Unsaved changes
                            </span>
                        )}
                        {savedMsg && (
                            <span className="text-sm text-green-400 flex items-center gap-1">
                                <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" strokeWidth={2.5} stroke="currentColor">
                                    <path strokeLinecap="round" strokeLinejoin="round" d="M4.5 12.75l6 6 9-13.5" />
                                </svg>
                                {savedMsg}
                            </span>
                        )}
                    </div>
                </div>
            </div>

            {showDBDialog && (
                <DBLocationDialog
                    onClose={() => setShowDBDialog(false)}
                    onSuccess={async () => {
                        setShowDBDialog(false);
                        await resetToLogin();
                    }}
                />
            )}
        </div>
    );
}
