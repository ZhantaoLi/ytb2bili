'use client';

import { useState, useEffect, useCallback, useRef } from 'react';
import { FileText, Download, Upload, Save, Clock, Loader2, CheckCircle2, AlertCircle } from 'lucide-react';
import { apiFetch } from '@/lib/api';

interface SubtitleFileItem {
  filename: string;
  role: string;
  language: string;
  size_bytes: number;
  line_count: number;
  cue_count: number;
  content: string;
  truncated: boolean;
  updated_at: string;
  download_path: string;
}

interface SubtitleEditorPanelProps {
  videoId: string;
  videoStatus?: string;
  onUpdated?: () => void;
}

export default function SubtitleEditorPanel({
  videoId,
  videoStatus,
  onUpdated,
}: SubtitleEditorPanelProps) {
  const [files, setFiles] = useState<SubtitleFileItem[]>([]);
  const [activeFile, setActiveFile] = useState<string>('');
  const [draftContent, setDraftContent] = useState<string>('');
  const [skipUpload, setSkipUpload] = useState(false);
  const [delayMinutes, setDelayMinutes] = useState(60);
  const [estimatedAt, setEstimatedAt] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [uploadingSub, setUploadingSub] = useState(false);
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; text: string } | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const loadSubtitles = useCallback(async () => {
    setLoading(true);
    try {
      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/subtitles`);
      const json = await res.json();
      if ((json.code === 200 || json.code === 0) && json.data) {
        const list: SubtitleFileItem[] = Array.isArray(json.data.files) ? json.data.files : [];
        setFiles(list);
        setSkipUpload(Boolean(json.data.skip_subtitle_upload));
        setDelayMinutes(
          typeof json.data.subtitle_upload_delay_minutes === 'number'
            ? json.data.subtitle_upload_delay_minutes
            : 60
        );
        setEstimatedAt(json.data.estimated_upload_at || '');
        if (list.length > 0) {
          const target = list.find((f) => f.filename === activeFile) || list[0];
          setActiveFile(target.filename);
          setDraftContent(target.content);
        } else {
          setActiveFile('');
          setDraftContent('');
        }
      }
    } catch (err) {
      console.error('加载字幕信息失败:', err);
    } finally {
      setLoading(false);
    }
  }, [videoId, activeFile]);

  useEffect(() => {
    loadSubtitles();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [videoId]);

  const currentFile = files.find((f) => f.filename === activeFile) || null;

  const handleSelectFile = (filename: string) => {
    setActiveFile(filename);
    const found = files.find((f) => f.filename === filename);
    setDraftContent(found?.content || '');
    setFeedback(null);
  };

  const handleSaveContent = async () => {
    const targetName = activeFile || 'zh.srt';
    setSaving(true);
    setFeedback(null);
    try {
      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/subtitles`, {
        method: 'PUT',
        body: JSON.stringify({
          filename: targetName,
          content: draftContent,
        }),
      });
      const json = await res.json();
      if (json.code === 200 || json.code === 0) {
        setFeedback({ type: 'success', text: `已保存字幕 ${targetName}` });
        await loadSubtitles();
        onUpdated?.();
      } else {
        setFeedback({ type: 'error', text: json.message || '保存字幕失败' });
      }
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '保存失败' });
    } finally {
      setSaving(false);
    }
  };

  const handleToggleSkip = async (next: boolean) => {
    setSkipUpload(next);
    setFeedback(null);
    try {
      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/subtitles`, {
        method: 'PUT',
        body: JSON.stringify({ skip_subtitle_upload: next }),
      });
      const json = await res.json();
      if (json.code === 200 || json.code === 0) {
        setFeedback({
          type: 'success',
          text: next ? '已设置为跳过上传字幕' : '已恢复允许上传字幕',
        });
        onUpdated?.();
      } else {
        setSkipUpload(!next);
        setFeedback({ type: 'error', text: json.message || '更新失败' });
      }
    } catch {
      setSkipUpload(!next);
      setFeedback({ type: 'error', text: '网络错误，更新失败' });
    }
  };

  const decodeLocalSubtitleFile = async (file: File): Promise<{ text: string; transcodedFrom?: string }> => {
    const buf = await file.arrayBuffer();
    const bytes = new Uint8Array(buf);
    // 检测 UTF-16 BOM
    if (bytes.length >= 2 && bytes[0] === 0xff && bytes[1] === 0xfe) {
      return { text: new TextDecoder('utf-16le').decode(bytes), transcodedFrom: 'UTF-16LE' };
    }
    if (bytes.length >= 2 && bytes[0] === 0xfe && bytes[1] === 0xff) {
      return { text: new TextDecoder('utf-16be').decode(bytes), transcodedFrom: 'UTF-16BE' };
    }
    try {
      return { text: new TextDecoder('utf-8', { fatal: true }).decode(bytes) };
    } catch {
      try {
        return { text: new TextDecoder('gb18030', { fatal: true }).decode(bytes), transcodedFrom: 'GBK/GB18030' };
      } catch {
        throw new Error('字幕文件编码无法识别，请转换为 UTF-8 编码的 .srt 文件后重试');
      }
    }
  };

  const handleLocalFileReplace = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      if (file.size > 2 * 1024 * 1024) {
        setFeedback({ type: 'error', text: '本地字幕文件超过 2MB 上限' });
        return;
      }
      const { text, transcodedFrom } = await decodeLocalSubtitleFile(file);
      if (!text.includes('-->')) {
        setFeedback({ type: 'error', text: '字幕文件缺少有效的时间轴标记 (-->)' });
        return;
      }
      const targetName = activeFile || 'zh.srt';
      setSaving(true);
      setFeedback(null);
      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/subtitles`, {
        method: 'PUT',
        body: JSON.stringify({ filename: targetName, content: text, replace_full_file: true }),
      });
      const json = await res.json();
      if (json.code === 200 || json.code === 0) {
        const encHint = transcodedFrom ? `（已自动从 ${transcodedFrom} 转为 UTF-8）` : '';
        setFeedback({ type: 'success', text: `已用本地文件完整替换 ${targetName}${encHint}` });
        await loadSubtitles();
        onUpdated?.();
      } else {
        setFeedback({ type: 'error', text: json.message || '替换字幕失败' });
      }
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '读取本地文件失败' });
    } finally {
      setSaving(false);
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  };

  const handleDownload = async () => {
    if (!currentFile) return;
    try {
      const apiPath = currentFile.download_path.startsWith('/api/v1/')
        ? currentFile.download_path.slice('/api/v1'.length)
        : currentFile.download_path;
      const res = await apiFetch(apiPath, { headers: { Accept: '*/*' } });
      if (!res.ok) throw new Error(`下载失败 (${res.status})`);
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = currentFile.filename;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 10_000);
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '下载失败' });
    }
  };

  const handleUploadSubtitleNow = async () => {
    setUploadingSub(true);
    setFeedback(null);
    try {
      const res = await apiFetch(`/videos/${encodeURIComponent(videoId)}/upload/subtitle`, {
        method: 'POST',
      });
      const json = await res.json();
      if (json.code === 200 || json.code === 0) {
        setFeedback({ type: 'success', text: json.message || '已触发字幕立即上传' });
        onUpdated?.();
      } else {
        setFeedback({ type: 'error', text: json.message || '触发字幕上传失败' });
      }
    } catch (err: unknown) {
      setFeedback({ type: 'error', text: err instanceof Error ? err.message : '网络错误' });
    } finally {
      setUploadingSub(false);
    }
  };

  if (loading) {
    return (
      <div className="rounded-xl border border-zinc-200 dark:border-zinc-800 bg-white dark:bg-white/[0.02] p-4 text-xs text-zinc-500 flex items-center gap-2">
        <Loader2 className="w-4 h-4 animate-spin" />
        <span>加载字幕文件...</span>
      </div>
    );
  }

  return (
    <div className="rounded-xl border border-zinc-200 dark:border-zinc-800 bg-white dark:bg-white/[0.02] p-4 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <FileText className="w-4 h-4 text-indigo-500" />
          <h5 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">字幕预览与管理</h5>
        </div>

        <label className="inline-flex items-center gap-1.5 text-xs text-zinc-600 dark:text-zinc-300 cursor-pointer">
          <input
            type="checkbox"
            checked={skipUpload}
            onChange={(e) => handleToggleSkip(e.target.checked)}
            className="rounded border-zinc-300 text-amber-600 focus:ring-amber-500"
          />
          <span>不上传字幕（跳过）</span>
        </label>
      </div>

      {/* 状态 300 / 399 延迟调度提示 + 立即上传按钮 */}
      {(videoStatus === '300' || videoStatus === '399') && !skipUpload && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-indigo-200/80 dark:border-indigo-500/30 bg-indigo-50/60 dark:bg-indigo-500/10 px-3 py-2 text-xs text-indigo-800 dark:text-indigo-200">
          <div className="flex items-center gap-1.5">
            <Clock className="w-3.5 h-3.5 shrink-0" />
            <span>
              {delayMinutes === 0
                ? '当前字幕延迟配置为 0 分钟，调度器将尽快自动上传字幕'
                : estimatedAt
                  ? `预计自动上传字幕时间：${new Date(estimatedAt).toLocaleString('zh-CN')}（延迟 ${delayMinutes} 分钟）`
                  : `视频上传满 ${delayMinutes} 分钟后自动上传字幕`}
            </span>
          </div>
          <button
            type="button"
            onClick={handleUploadSubtitleNow}
            disabled={uploadingSub}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-indigo-600 hover:bg-indigo-500 text-white font-medium disabled:opacity-50"
          >
            {uploadingSub ? <Loader2 className="w-3 h-3 animate-spin" /> : <Upload className="w-3 h-3" />}
            <span>立即上传字幕</span>
          </button>
        </div>
      )}

      {feedback && (
        <div
          className={`flex items-center gap-2 rounded-lg border px-3 py-1.5 text-xs ${
            feedback.type === 'success'
              ? 'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300'
              : 'border-rose-200 bg-rose-50 text-rose-800 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300'
          }`}
        >
          {feedback.type === 'success' ? (
            <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
          ) : (
            <AlertCircle className="w-3.5 h-3.5 shrink-0" />
          )}
          <span>{feedback.text}</span>
        </div>
      )}

      {files.length === 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-500 dark:text-zinc-400 py-2">
          <span>当前目录暂无 .srt 字幕文件，可手动上传本地 .srt 作为 zh.srt。</span>
          <div>
            <input
              ref={fileInputRef}
              type="file"
              accept=".srt,text/plain"
              onChange={handleLocalFileReplace}
              className="hidden"
            />
            <button
              type="button"
              onClick={() => fileInputRef.current?.click()}
              className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border border-zinc-300 dark:border-zinc-700 text-zinc-700 dark:text-zinc-200 hover:bg-zinc-50 dark:hover:bg-zinc-800"
            >
              <Upload className="w-3.5 h-3.5" />
              <span>上传本地 zh.srt</span>
            </button>
          </div>
        </div>
      ) : (
        <>
          {/* 字幕文件切换 Tab + 工具栏 */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap gap-1.5">
              {files.map((item) => (
                <button
                  key={item.filename}
                  type="button"
                  onClick={() => handleSelectFile(item.filename)}
                  className={`px-2.5 py-1 rounded-lg text-xs font-medium transition-colors ${
                    item.filename === activeFile
                      ? 'bg-indigo-600 text-white'
                      : 'bg-zinc-100 dark:bg-zinc-800 text-zinc-700 dark:text-zinc-300 hover:bg-zinc-200 dark:hover:bg-zinc-700'
                  }`}
                >
                  {item.filename}
                  <span className="ml-1 opacity-75">
                    ({item.role === 'translated' ? '译文' : '源字幕'} · {item.cue_count}条)
                  </span>
                </button>
              ))}
            </div>

            <div className="flex items-center gap-1.5">
              <input
                ref={fileInputRef}
                type="file"
                accept=".srt,text/plain"
                onChange={handleLocalFileReplace}
                className="hidden"
              />
              <button
                type="button"
                onClick={handleDownload}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-zinc-200 dark:border-zinc-700 text-xs text-zinc-700 dark:text-zinc-200 hover:bg-zinc-50 dark:hover:bg-zinc-800"
              >
                <Download className="w-3.5 h-3.5" />
                <span>下载</span>
              </button>
              <button
                type="button"
                onClick={() => fileInputRef.current?.click()}
                disabled={saving}
                title={`上传本地 .srt 完整替换当前选中的 ${activeFile || 'zh.srt'}`}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-zinc-200 dark:border-zinc-700 text-xs text-zinc-700 dark:text-zinc-200 hover:bg-zinc-50 dark:hover:bg-zinc-800 disabled:opacity-50"
              >
                <Upload className="w-3.5 h-3.5" />
                <span>替换 {activeFile || 'zh.srt'}</span>
              </button>
              <button
                type="button"
                onClick={handleSaveContent}
                disabled={saving || Boolean(currentFile?.truncated)}
                title={currentFile?.truncated ? '字幕超过 512KB 预览上限，已禁止直接覆盖，请使用「替换」上传完整文件' : '保存当前编辑的字幕'}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs text-white disabled:opacity-50 disabled:cursor-not-allowed"
              >
                {saving ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />}
                <span>保存修改</span>
              </button>
            </div>
          </div>

          <textarea
            rows={8}
            value={draftContent}
            readOnly={Boolean(currentFile?.truncated)}
            onChange={(e) => setDraftContent(e.target.value)}
            spellCheck={false}
            className="w-full rounded-lg border border-zinc-200 dark:border-zinc-700 bg-zinc-50 dark:bg-zinc-950 p-3 font-mono text-xs text-zinc-800 dark:text-zinc-200 leading-relaxed read-only:opacity-80"
          />
          {currentFile?.truncated && (
            <p className="text-[11px] text-amber-600 dark:text-amber-400">
              该字幕文件超过 512 KB 预览上限，当前文本框为只读且已禁用直接保存，避免截断原文件；请先「下载」或直接用「替换 {activeFile || 'zh.srt'}」上传完整本地字幕。
            </p>
          )}
        </>
      )}
    </div>
  );
}
