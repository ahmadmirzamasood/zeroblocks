import { useEffect, useRef, useState } from 'react';
import { IconUpload } from '../components/Icons';
import {
  ApiError,
  getImportJob,
  getImportReportDownloadURL,
  listImportJobs,
  previewWXRImport,
  startWXRImport,
  type ImportJobStatus,
  type ImportOptions,
  type ImportPreview,
} from '../lib/api';

type WizardStep = 'upload' | 'preview' | 'progress' | 'report';

const DEFAULT_OPTIONS: ImportOptions = {
  download_media: true,
  import_comments: true,
  import_menus: true,
  create_redirects: true,
};

export function ImportPage() {
  const [step, setStep] = useState<WizardStep>('upload');
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [options, setOptions] = useState<ImportOptions>(DEFAULT_OPTIONS);
  const [preview, setPreview] = useState<ImportPreview | null>(null);
  const [activeJob, setActiveJob] = useState<ImportJobStatus | null>(null);
  const [recentJobs, setRecentJobs] = useState<ImportJobStatus[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    void listImportJobs()
      .then(setRecentJobs)
      .catch(() => {
        // Ignore initial job list fetch errors.
      });
  }, []);

  // Poll job progress while running.
  useEffect(() => {
    if (!activeJob || (activeJob.status !== 'queued' && activeJob.status !== 'running')) {
      return;
    }
    const timer = window.setInterval(() => {
      void getImportJob(activeJob.id)
        .then((updated) => {
          setActiveJob(updated);
          if (updated.status === 'completed' || updated.status === 'failed') {
            setStep('report');
            void listImportJobs().then(setRecentJobs).catch(() => {});
          }
        })
        .catch((err: unknown) => {
          setError(err instanceof ApiError ? err.message : 'Failed to poll import progress.');
        });
    }, 500);

    return () => window.clearInterval(timer);
  }, [activeJob]);

  function handleFileChosen(file: File | null) {
    setError(null);
    setPreview(null);
    setSelectedFile(file);
  }

  async function handleRunPreview() {
    if (!selectedFile) {
      setError('Please select a WordPress WXR (.xml) export file first.');
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const result = await previewWXRImport(selectedFile);
      setPreview(result);
      setStep('preview');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to parse WXR XML file.');
    } finally {
      setBusy(false);
    }
  }

  async function handleStartImport() {
    if (!selectedFile) {
      setError('No file selected.');
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const job = await startWXRImport(selectedFile, options);
      setActiveJob(job);
      setStep('progress');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to start import.');
    } finally {
      setBusy(false);
    }
  }

  function handleReset() {
    setStep('upload');
    setSelectedFile(null);
    setPreview(null);
    setActiveJob(null);
    setError(null);
    if (fileInputRef.current) {
      fileInputRef.current.value = '';
    }
  }

  const steps: { id: WizardStep; label: string }[] = [
    { id: 'upload', label: '1. Upload XML' },
    { id: 'preview', label: '2. Dry-Run Preview' },
    { id: 'progress', label: '3. Importing' },
    { id: 'report', label: '4. Migration Report' },
  ];

  const currentIdx = steps.findIndex((s) => s.id === step);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
            WordPress XML Importer
          </h1>
          <p className="mt-1 text-sm text-slate-600">
            Stream a WordPress WXR (`.xml`) export with dry-run preview, bluemonday sanitization,
            SSRF-safe media downloads, and automatic 301 redirects.
          </p>
        </div>
        {step !== 'upload' && (
          <button
            type="button"
            onClick={handleReset}
            className="rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          >
            New Import
          </button>
        )}
      </div>

      {/* Stepper */}
      <ol className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {steps.map((s, idx) => {
          const isActive = idx === currentIdx;
          const isDone = idx < currentIdx;
          return (
            <li
              key={s.id}
              className={`rounded-xl border px-3.5 py-2.5 text-xs font-semibold ${
                isActive
                  ? 'border-slate-900 bg-slate-900 text-white'
                  : isDone
                    ? 'border-emerald-200 bg-emerald-50 text-emerald-800'
                    : 'border-slate-200 bg-white text-slate-500'
              }`}
            >
              {s.label}
            </li>
          );
        })}
      </ol>

      {error && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
          {error}
        </div>
      )}

      {/* Step 1: Upload */}
      {step === 'upload' && (
        <div className="rounded-2xl border border-slate-200 bg-white p-6 space-y-6">
          <div
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault();
              const f = e.dataTransfer.files?.[0] ?? null;
              handleFileChosen(f);
            }}
            className="flex flex-col items-center justify-center rounded-xl border-2 border-dashed border-slate-300 bg-slate-50 px-6 py-10 text-center"
          >
            <span className="flex h-11 w-11 items-center justify-center rounded-full bg-slate-900 text-white">
              <IconUpload className="h-5 w-5" />
            </span>
            <p className="mt-3 text-sm font-medium text-slate-900">
              {selectedFile ? selectedFile.name : 'Drop a WordPress WXR (.xml) file here'}
            </p>
            <p className="mt-1 text-xs text-slate-500">
              {selectedFile
                ? `${(selectedFile.size / 1024).toFixed(1)} KB selected`
                : 'Up to 50 MB. Nothing is written to the database until you confirm the preview.'}
            </p>
            <input
              ref={fileInputRef}
              type="file"
              accept=".xml,application/xml,text/xml"
              className="hidden"
              onChange={(e) => handleFileChosen(e.target.files?.[0] ?? null)}
            />
            <button
              type="button"
              onClick={() => fileInputRef.current?.click()}
              className="mt-4 rounded-lg border border-slate-300 bg-white px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-100"
            >
              Choose XML File
            </button>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <OptionToggle
              label="Download & rewrite media"
              description="Fetch referenced images via the SSRF-safe HTTP client into Media Library."
              checked={options.download_media}
              onChange={(v) => setOptions((o) => ({ ...o, download_media: v }))}
            />
            <OptionToggle
              label="Generate 301 redirects"
              description="Auto-create 301 redirect rules whenever old permalinks differ."
              checked={options.create_redirects}
              onChange={(v) => setOptions((o) => ({ ...o, create_redirects: v }))}
            />
            <OptionToggle
              label="Import comments"
              description="Preserve threaded comments sanitized with bluemonday."
              checked={options.import_comments}
              onChange={(v) => setOptions((o) => ({ ...o, import_comments: v }))}
            />
            <OptionToggle
              label="Import navigation menus"
              description="Reconstruct nested WordPress menus with rewritten URLs."
              checked={options.import_menus}
              onChange={(v) => setOptions((o) => ({ ...o, import_menus: v }))}
            />
          </div>

          <div className="flex justify-end">
            <button
              type="button"
              disabled={!selectedFile || busy}
              onClick={() => void handleRunPreview()}
              className="rounded-lg bg-slate-900 px-5 py-2.5 text-sm font-semibold text-white hover:bg-slate-800 disabled:opacity-50"
            >
              {busy ? 'Analyzing XML...' : 'Run Dry-Run Preview'}
            </button>
          </div>
        </div>
      )}

      {/* Step 2: Dry-Run Preview */}
      {step === 'preview' && preview && (
        <div className="space-y-5 rounded-2xl border border-slate-200 bg-white p-6">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
            <div>
              <h2 className="text-lg font-semibold text-slate-900">
                {preview.site_title || 'WordPress Export'}
              </h2>
              <p className="text-xs text-slate-500">
                Source: {preview.site_url || 'Unknown'} • WXR {preview.wxr_version || '1.2'} •
                Dry-run complete (no database changes made)
              </p>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setStep('upload')}
                className="rounded-lg border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
              >
                Back
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void handleStartImport()}
                className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-semibold text-white hover:bg-slate-800 disabled:opacity-50"
              >
                {busy ? 'Starting...' : 'Start Transactional Import'}
              </button>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
            <StatCard label="Posts" value={preview.counts.posts} />
            <StatCard label="Pages" value={preview.counts.pages} />
            <StatCard label="Drafts" value={preview.counts.drafts} />
            <StatCard label="Categories" value={preview.counts.categories} />
            <StatCard label="Tags" value={preview.counts.tags} />
            <StatCard label="Authors" value={preview.counts.authors} />
            <StatCard label="Comments" value={preview.counts.comments} />
            <StatCard label="Menus" value={preview.counts.menus} />
            <StatCard label="Menu Items" value={preview.counts.menu_items} />
            <StatCard label="Media URLs" value={preview.counts.media_urls} />
          </div>

          {preview.warnings.length > 0 && (
            <div className="rounded-xl border border-amber-200 bg-amber-50 p-4 text-xs text-amber-800 space-y-1">
              <p className="font-semibold">Warnings</p>
              {preview.warnings.map((w, i) => (
                <p key={i}>• {w}</p>
              ))}
            </div>
          )}

          {preview.media_urls.length > 0 && (
            <div>
              <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
                Referenced Media URLs ({preview.media_urls.length})
              </h3>
              <ul className="mt-2 max-h-40 overflow-y-auto rounded-lg border border-slate-200 bg-slate-50 p-3 text-xs font-mono text-slate-700 space-y-1">
                {preview.media_urls.map((u) => (
                  <li key={u} className="truncate">
                    {u}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {preview.shortcodes_detected.length > 0 && (
            <div>
              <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
                Unsupported Shortcodes Detected ({preview.shortcodes_detected.length})
              </h3>
              <div className="mt-2 overflow-x-auto rounded-lg border border-slate-200">
                <table className="min-w-full divide-y divide-slate-200 text-xs">
                  <thead className="bg-slate-50 text-left text-slate-500">
                    <tr>
                      <th className="px-3 py-2 font-medium">Shortcode</th>
                      <th className="px-3 py-2 font-medium">Content Item</th>
                      <th className="px-3 py-2 font-medium">Snippet</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100 bg-white">
                    {preview.shortcodes_detected.map((sc, idx) => (
                      <tr key={idx}>
                        <td className="px-3 py-2 font-mono font-semibold text-amber-700">
                          [{sc.shortcode}]
                        </td>
                        <td className="px-3 py-2 text-slate-700">{sc.item_title}</td>
                        <td className="px-3 py-2 font-mono text-slate-500">{sc.raw}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>
      )}

      {/* Step 3: Live Progress */}
      {step === 'progress' && activeJob && (
        <div className="rounded-2xl border border-slate-200 bg-white p-8 space-y-4">
          <div className="flex items-center justify-between">
            <div>
              <h2 className="text-lg font-semibold text-slate-900">{activeJob.stage}</h2>
              <p className="text-xs text-slate-500">
                File: {activeJob.filename} • Job ID: {activeJob.id}
              </p>
            </div>
            <span className="text-lg font-bold text-slate-900">{activeJob.progress_pct}%</span>
          </div>

          <div className="h-3 w-full overflow-hidden rounded-full bg-slate-100">
            <div
              className="h-full rounded-full bg-slate-900 transition-all duration-300"
              style={{ width: `${Math.max(5, activeJob.progress_pct)}%` }}
            />
          </div>

          <p className="text-xs text-slate-500">
            Processed {activeJob.processed_items} of {activeJob.total_items} items...
          </p>
        </div>
      )}

      {/* Step 4: Migration Report */}
      {step === 'report' && activeJob && (
        <div className="space-y-5 rounded-2xl border border-slate-200 bg-white p-6">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 pb-4">
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-lg font-semibold text-slate-900">Migration Report</h2>
                <span
                  className={`rounded-full px-2.5 py-0.5 text-xs font-semibold ${
                    activeJob.status === 'completed'
                      ? 'bg-emerald-100 text-emerald-800'
                      : 'bg-rose-100 text-rose-800'
                  }`}
                >
                  {activeJob.status}
                </span>
              </div>
              <p className="text-xs text-slate-500">
                Job {activeJob.id} • {activeJob.filename}
              </p>
            </div>

            {activeJob.report && (
              <a
                href={getImportReportDownloadURL(activeJob.id)}
                download={`migration-report-${activeJob.id}.json`}
                className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-semibold text-white hover:bg-slate-800"
              >
                Download Report (.json)
              </a>
            )}
          </div>

          {activeJob.error && (
            <div className="rounded-xl border border-rose-200 bg-rose-50 p-4 text-sm text-rose-700">
              {activeJob.error}
            </div>
          )}

          {activeJob.report && (
            <>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-6">
                <StatCard label="Posts" value={activeJob.report.counts.posts} />
                <StatCard label="Pages" value={activeJob.report.counts.pages} />
                <StatCard label="Drafts" value={activeJob.report.counts.drafts} />
                <StatCard label="Categories" value={activeJob.report.counts.categories} />
                <StatCard label="Tags" value={activeJob.report.counts.tags} />
                <StatCard label="Authors" value={activeJob.report.counts.authors} />
                <StatCard label="Comments" value={activeJob.report.counts.comments} />
                <StatCard label="Menus" value={activeJob.report.counts.menus} />
                <StatCard label="301 Redirects" value={activeJob.report.counts.redirects_created} />
                <StatCard label="Media Saved" value={activeJob.report.counts.media_downloaded} />
                <StatCard
                  label="SSRF Blocked"
                  value={activeJob.report.counts.media_blocked_ssrf}
                />
                <StatCard label="Media Failed" value={activeJob.report.counts.media_failed} />
              </div>

              {activeJob.report.redirects.length > 0 && (
                <div>
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
                    Generated 301 Redirects ({activeJob.report.redirects.length})
                  </h3>
                  <div className="mt-2 overflow-x-auto rounded-lg border border-slate-200">
                    <table className="min-w-full divide-y divide-slate-200 text-xs">
                      <thead className="bg-slate-50 text-left text-slate-500">
                        <tr>
                          <th className="px-3 py-2 font-medium">Old Path</th>
                          <th className="px-3 py-2 font-medium">New Target</th>
                          <th className="px-3 py-2 font-medium">Code</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-100 bg-white font-mono">
                        {activeJob.report.redirects.map((r, i) => (
                          <tr key={i}>
                            <td className="px-3 py-2 text-slate-700">{r.source_path}</td>
                            <td className="px-3 py-2 text-emerald-700">{r.target_url}</td>
                            <td className="px-3 py-2 text-slate-500">{r.status_code}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {activeJob.report.media.length > 0 && (
                <div>
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
                    Media Transfers ({activeJob.report.media.length})
                  </h3>
                  <div className="mt-2 overflow-x-auto rounded-lg border border-slate-200">
                    <table className="min-w-full divide-y divide-slate-200 text-xs">
                      <thead className="bg-slate-50 text-left text-slate-500">
                        <tr>
                          <th className="px-3 py-2 font-medium">Source URL</th>
                          <th className="px-3 py-2 font-medium">Status</th>
                          <th className="px-3 py-2 font-medium">Result</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-100 bg-white">
                        {activeJob.report.media.map((m, i) => (
                          <tr key={i}>
                            <td className="max-w-xs truncate px-3 py-2 font-mono text-slate-700">
                              {m.source_url}
                            </td>
                            <td className="px-3 py-2">
                              <span
                                className={`rounded px-2 py-0.5 font-semibold ${
                                  m.status === 'downloaded'
                                    ? 'bg-emerald-100 text-emerald-800'
                                    : m.status === 'blocked_ssrf'
                                      ? 'bg-rose-100 text-rose-800'
                                      : 'bg-amber-100 text-amber-800'
                                }`}
                              >
                                {m.status}
                              </span>
                            </td>
                            <td className="max-w-xs truncate px-3 py-2 font-mono text-slate-500">
                              {m.new_url || m.error || '—'}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {activeJob.report.unsupported_shortcodes.length > 0 && (
                <div>
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
                    Unsupported Shortcodes ({activeJob.report.unsupported_shortcodes.length})
                  </h3>
                  <div className="mt-2 overflow-x-auto rounded-lg border border-slate-200">
                    <table className="min-w-full divide-y divide-slate-200 text-xs">
                      <thead className="bg-slate-50 text-left text-slate-500">
                        <tr>
                          <th className="px-3 py-2 font-medium">Shortcode</th>
                          <th className="px-3 py-2 font-medium">Content</th>
                          <th className="px-3 py-2 font-medium">Action</th>
                          <th className="px-3 py-2 font-medium">Raw</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-100 bg-white">
                        {activeJob.report.unsupported_shortcodes.map((sc, i) => (
                          <tr key={i}>
                            <td className="px-3 py-2 font-mono font-semibold text-amber-700">
                              [{sc.shortcode}]
                            </td>
                            <td className="px-3 py-2 text-slate-700">{sc.item_title}</td>
                            <td className="px-3 py-2 text-slate-500">{sc.action}</td>
                            <td className="px-3 py-2 font-mono text-slate-500">{sc.raw}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      )}

      {/* Recent Jobs */}
      {recentJobs.length > 0 && (
        <div className="rounded-2xl border border-slate-200 bg-white p-5">
          <h2 className="text-sm font-semibold text-slate-900">Recent Import Jobs</h2>
          <div className="mt-3 divide-y divide-slate-100">
            {recentJobs.map((j) => (
              <div key={j.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div>
                  <span className="font-medium text-slate-800">{j.filename}</span>
                  <span className="ml-2 text-slate-500">({j.status})</span>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setActiveJob(j);
                      setStep(j.status === 'running' || j.status === 'queued' ? 'progress' : 'report');
                    }}
                    className="rounded border border-slate-200 px-2.5 py-1 font-medium text-slate-700 hover:bg-slate-50"
                  >
                    View
                  </button>
                  {j.report && (
                    <a
                      href={getImportReportDownloadURL(j.id)}
                      download={`migration-report-${j.id}.json`}
                      className="rounded bg-slate-900 px-2.5 py-1 font-medium text-white hover:bg-slate-800"
                    >
                      Report JSON
                    </a>
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

function StatCard({ label, value }: { label: string; value: number }) {
  return (
    <div className="rounded-xl border border-slate-200 bg-slate-50 p-3">
      <div className="text-xs font-medium text-slate-500">{label}</div>
      <div className="mt-1 text-xl font-semibold text-slate-900">{value}</div>
    </div>
  );
}

function OptionToggle({
  label,
  description,
  checked,
  onChange,
}: {
  label: string;
  description: string;
  checked: boolean;
  onChange: (next: boolean) => void;
}) {
  return (
    <label className="flex cursor-pointer items-start gap-3 rounded-xl border border-slate-200 p-3.5 hover:bg-slate-50">
      <input
        type="checkbox"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
        className="mt-0.5 h-4 w-4 rounded border-slate-300 text-slate-900 focus:ring-slate-900"
      />
      <span>
        <span className="block text-sm font-medium text-slate-900">{label}</span>
        <span className="block text-xs text-slate-500">{description}</span>
      </span>
    </label>
  );
}
