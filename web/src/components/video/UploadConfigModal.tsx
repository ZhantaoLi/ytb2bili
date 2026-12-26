'use client';

import { useState, useEffect, useCallback } from 'react';
import { createPortal } from 'react-dom';
import { X, Save, Upload, RotateCcw, Loader2, AlertCircle, CheckCircle2 } from 'lucide-react';
import { apiFetch } from '@/lib/api';
import BilibiliPartitionPicker from '@/components/bilibili/BilibiliPartitionPicker';

export interface EffectiveUploadConfig {
  title: string;
  description: string;
  tags: string;
  copyright: number;
  source: string;
  tid: number;
  dynamic: string;
  no_reprint: number;
  open_elec: number;
  selection_reserve: number;
  up_selection_reply: number;
  up_close_reply: number;
  up_close_reward: number;
  skip_subtitle_upload: boolean;
  customized?: boolean;
}

interface UploadConfigModalProps {
  videoId: string;
  videoStatus?: string;
  open: boolean;
  onClose: () => void;
  onSaved?: () => void;
  onUploaded?: () => void;
}

export default function UploadConfigModal({
  videoId,
  videoStatus,
  open,
  onClose,
  onSaved,
  onUploaded,
}: UploadConfigModalProps) {
  const [mounted, setMounted] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [resetting, setResetting] = useState(false);
  const [customized, setCustomized] = useState(false);
  const [hasSubtitles, setHasSubtitles] = useState(false);
  const [videoUrl, setVideoUrl] = useState('');
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; text: string } | null>(null);
  const [form, setForm] = useState<EffectiveUploadConfig>({
    title: '',
    description: '',
    tags: '',
    copyright: 2,
    source: '',
    tid: 122,
    dynamic: '',
    no_reprint: 0,
    open_elec: 0,
    selection_reserve: 0,
    up_selection_reply: 0,
    up_close_reply: 0,
    up_close_reward: 1,
    skip_subtitle_upload: false,
  });

  useEffect(() => {
    setMounted(true);
  }, []);

  const loadConfig = useCallback(async () => {
    setLoading(true);
    setFeedback(null);
    try {
      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/upload-config`);
      const json = await res.json();
      if ((json.code === 200 || json.code === 0) && json.data?.config) {
        setForm(json.data.config);
        setCustomized(Boolean(json.data.customized));
        setHasSubtitles(Boolean(json.data.has_subtitles));
        setVideoUrl(json.data.video_url || '');
      } else {
        setFeedback({ type: 'error', text: json.message || '加载投稿配置失败' });
      }
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '网络错误' });
    } finally {
      setLoading(false);
    }
  }, [videoId]);

  useEffect(() => {
    if (open) {
      loadConfig();
    }
  }, [open, loadConfig]);

  const persistConfig = async (): Promise<boolean> => {
    if (!form.tid || form.tid <= 0) {
      setFeedback({ type: 'error', text: '请选择有效的 B 站分区 (tid > 0)' });
      return false;
    }
    if (Array.from(form.title).length > 80) {
      setFeedback({ type: 'error', text: '标题长度不能超过 80 个字符' });
      return false;
    }
    if (Array.from(form.description).length > 2000) {
      setFeedback({ type: 'error', text: '简介长度不能超过 2000 个字符' });
      return false;
    }
    const payload: Record<string, unknown> = {
      title: form.title,
      description: form.description,
      copyright: form.copyright,
      source: form.copyright === 1 ? '' : form.source,
      tid: form.tid,
      dynamic: form.dynamic,
      no_reprint: form.no_reprint,
      open_elec: form.open_elec,
      skip_subtitle_upload: form.skip_subtitle_upload,
    };
    if (form.tags.trim() !== '') {
      payload.tags = form.tags.trim();
    }
    const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/upload-config`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
    const json = await res.json();
    if (json.code === 200 || json.code === 0) {
      setCustomized(true);
      return true;
    }
    setFeedback({ type: 'error', text: json.message || '保存投稿配置失败' });
    return false;
  };

  const handleSaveOnly = async () => {
    setSaving(true);
    setFeedback(null);
    try {
      const ok = await persistConfig();
      if (ok) {
        setFeedback({ type: 'success', text: '已保存单视频投稿配置（供定时或后续上传使用）' });
        onSaved?.();
      }
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '保存失败' });
    } finally {
      setSaving(false);
    }
  };

  const handleSaveAndUpload = async () => {
    setUploading(true);
    setFeedback(null);
    try {
      const ok = await persistConfig();
      if (!ok) return;

      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/upload/video`, {
        method: 'POST',
      });
      const json = await res.json();
      if (json.code === 200 || json.code === 0) {
        setFeedback({ type: 'success', text: json.message || '已保存并触发视频上传' });
        onUploaded?.();
        setTimeout(() => onClose(), 800);
      } else {
        setFeedback({ type: 'error', text: json.message || '触发视频上传失败' });
      }
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '上传请求失败' });
    } finally {
      setUploading(false);
    }
  };

  const handleReset = async () => {
    setResetting(true);
    setFeedback(null);
    try {
      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/upload-config`, {
        method: 'DELETE',
      });
      const json = await res.json();
      if ((json.code === 200 || json.code === 0) && json.data?.config) {
        setForm(json.data.config);
        setCustomized(false);
        setFeedback({ type: 'success', text: '已恢复为全局默认模板' });
        onSaved?.();
      } else {
        setFeedback({ type: 'error', text: json.message || '恢复默认失败' });
      }
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '恢复默认失败' });
    } finally {
      setResetting(false);
    }
  };

  if (!open || !mounted) return null;

  const canUploadNow = !videoStatus || ['200', '299'].includes(videoStatus);
  const titleLen = [...form.title].length;
  const descLen = [...form.description].length;

  return createPortal(
    <div className="fixed inset-0 z-[110] flex items-center justify-center bg-black/50 p-4 overflow-y-auto">
      <div className="bg-white dark:bg-zinc-900 rounded-2xl shadow-2xl border border-zinc-200 dark:border-zinc-800 w-full max-w-2xl max-h-[90vh] flex flex-col overflow-hidden">
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-zinc-200 dark:border-zinc-800">
          <div className="flex items-center gap-2">
            <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100">
              投稿信息确认与编辑
            </h3>
            {customized ? (
              <span className="text-[11px] px-2 py-0.5 rounded-full bg-indigo-100 dark:bg-indigo-500/20 text-indigo-700 dark:text-indigo-300">
                已单独定制
              </span>
            ) : (
              <span className="text-[11px] px-2 py-0.5 rounded-full bg-zinc-100 dark:bg-zinc-800 text-zinc-600 dark:text-zinc-400">
                使用全局默认模板
              </span>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-lg text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Body */}
        <div className="p-5 overflow-y-auto space-y-4 text-sm">
          {loading ? (
            <div className="py-12 flex items-center justify-center gap-2 text-zinc-500">
              <Loader2 className="w-5 h-5 animate-spin" />
              <span>正在加载投稿配置...</span>
            </div>
          ) : (
            <>
              {feedback && (
                <div
                  className={`flex items-center gap-2 rounded-lg border px-3 py-2 text-xs ${
                    feedback.type === 'success'
                      ? 'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300'
                      : 'border-rose-200 bg-rose-50 text-rose-800 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300'
                  }`}
                >
                  {feedback.type === 'success' ? (
                    <CheckCircle2 className="w-4 h-4 shrink-0" />
                  ) : (
                    <AlertCircle className="w-4 h-4 shrink-0" />
                  )}
                  <span>{feedback.text}</span>
                </div>
              )}

              {/* 标题 */}
              <div>
                <div className="flex items-center justify-between mb-1">
                  <label className="text-xs font-medium text-zinc-700 dark:text-zinc-300">投稿标题</label>
                  <span className={`text-xs ${titleLen > 80 ? 'text-rose-500 font-medium' : 'text-zinc-400'}`}>
                    {titleLen} / 80
                  </span>
                </div>
                <input
                  type="text"
                  value={form.title}
                  onChange={(e) => setForm((prev) => ({ ...prev, title: e.target.value }))}
                  className="w-full rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-3 py-2 text-sm text-zinc-900 dark:text-zinc-100"
                />
              </div>

              {/* 简介 */}
              <div>
                <div className="flex items-center justify-between mb-1">
                  <label className="text-xs font-medium text-zinc-700 dark:text-zinc-300">视频简介</label>
                  <span className={`text-xs ${descLen > 1800 ? 'text-amber-500' : 'text-zinc-400'}`}>
                    {descLen} / 2000
                  </span>
                </div>
                <textarea
                  rows={4}
                  value={form.description}
                  onChange={(e) => setForm((prev) => ({ ...prev, description: e.target.value }))}
                  className="w-full rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-3 py-2 text-sm text-zinc-900 dark:text-zinc-100"
                />
              </div>

              {/* 标签 */}
              <div>
                <label className="block text-xs font-medium text-zinc-700 dark:text-zinc-300 mb-1">
                  标签（英文逗号分隔）
                </label>
                <input
                  type="text"
                  value={form.tags}
                  onChange={(e) => setForm((prev) => ({ ...prev, tags: e.target.value }))}
                  placeholder="例如：露营,雨声,自然风景"
                  className="w-full rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-3 py-2 text-sm text-zinc-900 dark:text-zinc-100"
                />
              </div>

              {/* 分区 */}
              <div className="rounded-xl border border-zinc-200 dark:border-zinc-800 p-3.5 bg-zinc-50/60 dark:bg-zinc-950/40">
                <label className="block text-xs font-medium text-zinc-700 dark:text-zinc-300 mb-2">
                  投稿分区 (tid)
                </label>
                <BilibiliPartitionPicker
                  value={form.tid}
                  onChange={(tid) => setForm((prev) => ({ ...prev, tid }))}
                  compact
                />
              </div>

              {/* 版权与转载来源 */}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-medium text-zinc-700 dark:text-zinc-300 mb-1">
                    版权类型
                  </label>
                  <select
                    value={form.copyright}
                    onChange={(e) => {
                      const nextCopyright = Number(e.target.value);
                      setForm((prev) => ({
                        ...prev,
                        copyright: nextCopyright,
                        source: nextCopyright === 1 ? '' : prev.source,
                      }));
                    }}
                    className="w-full rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-3 py-2 text-sm text-zinc-900 dark:text-zinc-100"
                  >
                    <option value={2}>转载 (2)</option>
                    <option value={1}>自制 (1)</option>
                  </select>
                </div>
                <div>
                  <label className="block text-xs font-medium text-zinc-700 dark:text-zinc-300 mb-1">
                    转载来源（留空自动填原视频 URL）
                  </label>
                  <input
                    type="text"
                    value={form.source}
                    onChange={(e) => setForm((prev) => ({ ...prev, source: e.target.value }))}
                    placeholder={videoUrl || '留空自动使用原视频链接'}
                    disabled={form.copyright === 1}
                    className="w-full rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-3 py-2 text-sm text-zinc-900 dark:text-zinc-100 disabled:opacity-50"
                  />
                </div>
              </div>

              {/* 动态文案 */}
              <div>
                <label className="block text-xs font-medium text-zinc-700 dark:text-zinc-300 mb-1">
                  粉丝动态文案（可选）
                </label>
                <input
                  type="text"
                  value={form.dynamic}
                  onChange={(e) => setForm((prev) => ({ ...prev, dynamic: e.target.value }))}
                  placeholder="留空则不额外附带动态文案"
                  className="w-full rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 px-3 py-2 text-sm text-zinc-900 dark:text-zinc-100"
                />
              </div>

              {/* 开关项 */}
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5 pt-1">
                {[
                  { key: 'no_reprint', label: '禁止转载', unsupported: false },
                  { key: 'open_elec', label: '开启充电面板', unsupported: false },
                  { key: 'up_selection_reply', label: '展示推荐评论', unsupported: true },
                  { key: 'up_close_reply', label: '关闭评论', unsupported: true },
                  { key: 'up_close_reward', label: '关闭打赏', unsupported: true },
                ].map((item) => {
                  const k = item.key as keyof EffectiveUploadConfig;
                  const checked = Number(form[k]) === 1;
                  return (
                    <label
                      key={item.key}
                      title={item.unsupported ? '当前 B 站投稿 SDK 暂不支持此开关' : undefined}
                      className={`flex items-center gap-2 rounded-lg border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-700 dark:text-zinc-300 ${
                        item.unsupported ? 'opacity-50 cursor-not-allowed' : 'cursor-pointer'
                      }`}
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={item.unsupported}
                        onChange={(e) =>
                          setForm((prev) => ({ ...prev, [k]: e.target.checked ? 1 : 0 }))
                        }
                        className="rounded border-zinc-300 text-indigo-600 focus:ring-indigo-500 disabled:opacity-50"
                      />
                      <span>
                        {item.label}
                        {item.unsupported && <span className="ml-1 text-[10px] text-zinc-400">(SDK暂不支持)</span>}
                      </span>
                    </label>
                  );
                })}
                <label className="flex items-center gap-2 rounded-lg border border-amber-200 dark:border-amber-500/30 bg-amber-50/50 dark:bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={form.skip_subtitle_upload}
                    onChange={(e) =>
                      setForm((prev) => ({ ...prev, skip_subtitle_upload: e.target.checked }))
                    }
                    className="rounded border-amber-300 text-amber-600 focus:ring-amber-500"
                  />
                  <span>跳过字幕上传{!hasSubtitles ? '（无字幕）' : ''}</span>
                </label>
              </div>
            </>
          )}
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center justify-between gap-2 px-5 py-3.5 border-t border-zinc-200 dark:border-zinc-800 bg-zinc-50/80 dark:bg-zinc-950/60">
          <button
            type="button"
            onClick={handleReset}
            disabled={loading || resetting || saving || uploading}
            className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-200/70 dark:hover:bg-zinc-800 rounded-lg disabled:opacity-50"
          >
            <RotateCcw className={`w-3.5 h-3.5 ${resetting ? 'animate-spin' : ''}`} />
            <span>恢复为全局默认模板</span>
          </button>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={handleSaveOnly}
              disabled={loading || saving || uploading}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 text-xs font-medium rounded-lg border border-zinc-300 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-800 dark:text-zinc-200 hover:bg-zinc-50 dark:hover:bg-zinc-800 disabled:opacity-50"
            >
              {saving ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />}
              <span>仅保存</span>
            </button>

            {canUploadNow && (
              <button
                type="button"
                onClick={handleSaveAndUpload}
                disabled={loading || saving || uploading}
                className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-medium rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white shadow-sm disabled:opacity-50"
              >
                {uploading ? (
                  <Loader2 className="w-3.5 h-3.5 animate-spin" />
                ) : (
                  <Upload className="w-3.5 h-3.5" />
                )}
                <span>保存并立即上传</span>
              </button>
            )}
          </div>
        </div>
      </div>
    </div>,
    document.body
  );
}
