"use client";

import Link from 'next/link';
import { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Cookie,
  Globe,
  RefreshCw,
  Rocket,
  Sparkles,
  Tv,
} from 'lucide-react';
import { apiFetch } from '@/lib/api';

const DISMISS_STORAGE_KEY = 'ytb2bili_quickstart_dismissed';

interface AuthStatusData {
  bilibili_connected?: boolean;
  bilibili_user?: {
    name?: string;
    mid?: string;
  };
}

interface RuntimeStatusData {
  yt_dlp?: {
    installed: boolean;
    path?: string;
    version?: string;
  };
  ffmpeg?: {
    installed: boolean;
    path?: string;
  };
  node?: {
    installed: boolean;
    path?: string;
  };
  proxy?: {
    useProxy: boolean;
    proxyHost: string;
  };
  youtube_cookies?: {
    exists: boolean;
    format: string;
    cookie_count: number;
    has_auth_cookies: boolean;
  };
  auto_upload?: boolean;
}

interface VideosSummaryData {
  total?: number;
}

export default function QuickStartChecklist() {
  const [loading, setLoading] = useState(true);
  const [loadState, setLoadState] = useState<'loading' | 'ready' | 'unauthorized' | 'error'>('loading');
  const [errorMessage, setErrorMessage] = useState('');
  const [expanded, setExpanded] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  const [initialized, setInitialized] = useState(false);

  const [biliConnected, setBiliConnected] = useState(false);
  const [biliName, setBiliName] = useState('');
  const [runtime, setRuntime] = useState<RuntimeStatusData | null>(null);
  const [videoTotal, setVideoTotal] = useState(0);

  const loadStatus = useCallback(async () => {
    setLoading(true);
    setErrorMessage('');
    try {
      const [authRes, runtimeRes, videosRes] = await Promise.all([
        apiFetch('/auth/status'),
        apiFetch('/config/runtime-status'),
        apiFetch('/videos?page=1&limit=1'),
      ]);

      if (authRes.status === 401 || runtimeRes.status === 401 || videosRes.status === 401) {
        setLoadState('unauthorized');
        setInitialized(true);
        return;
      }

      const [authJson, runtimeJson, videosJson] = await Promise.all([
        authRes.json().catch(() => null),
        runtimeRes.json().catch(() => null),
        videosRes.json().catch(() => null),
      ]);

      if (
        !authRes.ok ||
        !runtimeRes.ok ||
        authJson?.code !== 200 ||
        runtimeJson?.code !== 200 ||
        !runtimeJson?.data
      ) {
        setLoadState('error');
        setErrorMessage('状态检测失败，请检查后端服务后重试');
        setInitialized(true);
        return;
      }

      const authData: AuthStatusData | undefined = authJson?.data;
      const connected = Boolean(authData?.bilibili_connected);
      setBiliConnected(connected);
      setBiliName(authData?.bilibili_user?.name || authData?.bilibili_user?.mid || '');

      const rtData: RuntimeStatusData = runtimeJson.data;
      setRuntime(rtData);

      const vidData: VideosSummaryData | undefined = videosRes.ok ? videosJson?.data : undefined;
      setVideoTotal(typeof vidData?.total === 'number' ? vidData.total : 0);

      setLoadState('ready');
      if (!initialized) {
        const savedDismiss =
          typeof window !== 'undefined' && localStorage.getItem(DISMISS_STORAGE_KEY) === '1';
        setDismissed(savedDismiss);

        const cookiesReady = Boolean(rtData?.youtube_cookies?.exists && rtData?.youtube_cookies?.has_auth_cookies);
        const toolsReady = Boolean(rtData?.yt_dlp?.installed && rtData?.ffmpeg?.installed);
        const allCoreReady = connected && cookiesReady && toolsReady;

        setExpanded(!savedDismiss && !allCoreReady);
        setInitialized(true);
      }
    } catch {
      setLoadState('error');
      setErrorMessage('无法连接后端状态接口，请检查服务是否正常运行');
      if (!initialized) {
        setInitialized(true);
      }
    } finally {
      setLoading(false);
    }
  }, [initialized]);

  useEffect(() => {
    loadStatus();
  }, [loadStatus]);

  const cookiesExists = Boolean(runtime?.youtube_cookies?.exists);
  const cookiesHasAuth = Boolean(runtime?.youtube_cookies?.has_auth_cookies);
  const cookiesCount = runtime?.youtube_cookies?.cookie_count ?? 0;
  const cookiesReady = cookiesExists && cookiesHasAuth;

  const ytdlpOk = Boolean(runtime?.yt_dlp?.installed);
  const ffmpegOk = Boolean(runtime?.ffmpeg?.installed);
  const nodeOk = Boolean(runtime?.node?.installed);
  const proxyOn = Boolean(runtime?.proxy?.useProxy && runtime?.proxy?.proxyHost);
  const toolsReady = ytdlpOk && ffmpegOk;

  const readyCount = [biliConnected, cookiesReady, toolsReady].filter(Boolean).length;
  const allCoreReady = readyCount === 3;

  const handleToggleDismiss = () => {
    const next = !dismissed;
    setDismissed(next);
    if (typeof window !== 'undefined') {
      if (next) {
        localStorage.setItem(DISMISS_STORAGE_KEY, '1');
      } else {
        localStorage.removeItem(DISMISS_STORAGE_KEY);
      }
    }
    if (next) {
      setExpanded(false);
    }
  };

  const focusSubmitInput = () => {
    if (typeof document === 'undefined') return;
    const el = document.getElementById('video-url') as HTMLInputElement | null;
    if (el) {
      el.scrollIntoView({ behavior: 'smooth', block: 'center' });
      el.focus();
    }
  };

  if (!initialized && loading) {
    return null;
  }

  if (loadState === 'unauthorized') {
    return (
      <div className="glass-panel rounded-2xl px-4 py-3 sm:px-5 flex items-center justify-between gap-3">
        <span className="inline-flex items-center gap-1.5 text-xs font-medium text-amber-700 dark:text-amber-300">
          <AlertTriangle className="w-4 h-4 flex-shrink-0" />
          登录状态已失效，请重新登录后查看运行环境状态
        </span>
      </div>
    );
  }

  if (loadState === 'error') {
    return (
      <div className="glass-panel rounded-2xl px-4 py-3 sm:px-5 flex flex-wrap items-center justify-between gap-3">
        <span className="inline-flex items-center gap-1.5 text-xs font-medium text-rose-700 dark:text-rose-300">
          <AlertTriangle className="w-4 h-4 flex-shrink-0" />
          {errorMessage || '状态检测失败，请检查后端服务'}
        </span>
        <button
          type="button"
          onClick={loadStatus}
          disabled={loading}
          className="inline-flex items-center gap-1 rounded-lg border border-zinc-200 dark:border-zinc-700/80 bg-white/70 dark:bg-zinc-800/70 px-2.5 py-1 text-xs font-medium text-zinc-700 dark:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800 transition-colors disabled:opacity-50"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          重试检测
        </button>
      </div>
    );
  }

  return (
    <div className="glass-panel rounded-2xl overflow-hidden">
      {/* 顶部紧凑状态栏（折叠态始终可见，充当运行就绪条） */}
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 sm:px-5">
        <div className="flex flex-wrap items-center gap-2.5 min-w-0">
          {allCoreReady ? (
            <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/10 px-2.5 py-1 text-xs font-medium text-emerald-700 dark:text-emerald-300 border border-emerald-500/20">
              <CheckCircle2 className="w-3.5 h-3.5" />
              运行环境就绪 ({readyCount}/3)
            </span>
          ) : (
            <span className="inline-flex items-center gap-1.5 rounded-full bg-amber-500/10 px-2.5 py-1 text-xs font-medium text-amber-700 dark:text-amber-300 border border-amber-500/20">
              <AlertTriangle className="w-3.5 h-3.5" />
              快速上手待完成 ({readyCount}/3)
            </span>
          )}

          <div className="hidden sm:flex items-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
            <span className={biliConnected ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'}>
              B站{biliConnected ? `已绑定${biliName ? `(${biliName})` : ''}` : '未绑定'}
            </span>
            <span>·</span>
            <span className={cookiesReady ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'}>
              Cookies {cookiesReady ? `${cookiesCount}条` : cookiesExists ? '缺登录态' : '未配置'}
            </span>
            <span>·</span>
            <span className={toolsReady ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'}>
              依赖{toolsReady ? '正常' : '缺失'}
            </span>
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          {expanded && (
            <>
              <button
                type="button"
                onClick={loadStatus}
                disabled={loading}
                className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs text-zinc-500 hover:bg-zinc-200/70 dark:text-zinc-400 dark:hover:bg-zinc-800 transition-colors"
                title="重新检测状态"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
                <span className="hidden sm:inline">刷新</span>
              </button>
              <button
                type="button"
                onClick={handleToggleDismiss}
                className="rounded-lg px-2 py-1 text-xs text-zinc-500 hover:bg-zinc-200/70 dark:text-zinc-400 dark:hover:bg-zinc-800 transition-colors"
              >
                {dismissed ? '恢复自动展开' : '不再自动展开'}
              </button>
            </>
          )}
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            className="inline-flex items-center gap-1 rounded-lg border border-zinc-200 dark:border-zinc-700/80 bg-white/70 dark:bg-zinc-800/70 px-2.5 py-1 text-xs font-medium text-zinc-700 dark:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800 transition-colors"
          >
            {expanded ? (
              <>
                收起
                <ChevronUp className="w-3.5 h-3.5" />
              </>
            ) : (
              <>
                展开指南
                <ChevronDown className="w-3.5 h-3.5" />
              </>
            )}
          </button>
        </div>
      </div>

      {/* 展开态：3 列核心必配卡片 + 底部精简提示条 */}
      {expanded && (
        <div className="border-t border-zinc-200/70 dark:border-zinc-800/80 px-4 py-4 sm:px-5 space-y-3.5">
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            {/* 1. B 站账号 */}
            <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/70 dark:bg-zinc-900/50 p-3.5 flex flex-col justify-between gap-2.5">
              <div className="space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                    <Tv className="w-4 h-4 text-pink-500" />
                    1. B 站账号
                  </span>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                      biliConnected
                        ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'bg-amber-500/10 text-amber-700 dark:text-amber-300'
                    }`}
                  >
                    {biliConnected ? '已绑定' : '必配'}
                  </span>
                </div>
                <p className="text-xs text-zinc-600 dark:text-zinc-400">
                  {biliConnected
                    ? `当前账号：${biliName || '已连接'}，可直接投稿和同步分区。`
                    : '扫码绑定 B 站账号后，才能上传视频、同步分区与字幕。'}
                </p>
              </div>
              <Link
                href="/accounts"
                className="inline-flex items-center gap-1 text-xs font-medium text-indigo-600 dark:text-indigo-400 hover:underline"
              >
                {biliConnected ? '管理账号绑定' : '前往扫码绑定'}
                <ArrowRight className="w-3.5 h-3.5" />
              </Link>
            </div>

            {/* 2. YouTube Cookies */}
            <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/70 dark:bg-zinc-900/50 p-3.5 flex flex-col justify-between gap-2.5">
              <div className="space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                    <Cookie className="w-4 h-4 text-amber-500" />
                    2. YouTube Cookies
                  </span>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                      cookiesReady
                        ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'bg-amber-500/10 text-amber-700 dark:text-amber-300'
                    }`}
                  >
                    {cookiesReady ? `有效 · ${cookiesCount} 条` : cookiesExists ? '缺登录态' : '必配'}
                  </span>
                </div>
                <p className="text-xs text-zinc-600 dark:text-zinc-400">
                  支持直接粘贴浏览器单行 Cookie 请求头或 Netscape 格式，保存时自动转换，无需手动处理。
                </p>
              </div>
              <Link
                href="/settings?tab=cookies"
                className="inline-flex items-center gap-1 text-xs font-medium text-indigo-600 dark:text-indigo-400 hover:underline"
              >
                {cookiesReady ? '更新 YouTube Cookies' : '前往配置 Cookies'}
                <ArrowRight className="w-3.5 h-3.5" />
              </Link>
            </div>

            {/* 3. 运行环境与代理 */}
            <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/70 dark:bg-zinc-900/50 p-3.5 flex flex-col justify-between gap-2.5">
              <div className="space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                    <Globe className="w-4 h-4 text-sky-500" />
                    3. 代理与运行环境
                  </span>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                      toolsReady
                        ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'bg-rose-500/10 text-rose-700 dark:text-rose-300'
                    }`}
                  >
                    {toolsReady ? '依赖正常' : '缺少依赖'}
                  </span>
                </div>
                <div className="flex flex-wrap gap-1.5 text-[11px]">
                  <span
                    className={`rounded-md px-2 py-0.5 border ${
                      ytdlpOk
                        ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'border-rose-500/25 bg-rose-500/10 text-rose-700 dark:text-rose-300'
                    }`}
                    title={runtime?.yt_dlp?.path || ''}
                  >
                    yt-dlp {ytdlpOk ? runtime?.yt_dlp?.version || '已安装' : '未找到'}
                  </span>
                  <span
                    className={`rounded-md px-2 py-0.5 border ${
                      ffmpegOk
                        ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'border-rose-500/25 bg-rose-500/10 text-rose-700 dark:text-rose-300'
                    }`}
                  >
                    ffmpeg {ffmpegOk ? '已安装' : '未找到'}
                  </span>
                  <span
                    className={`rounded-md px-2 py-0.5 border ${
                      nodeOk
                        ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'border-zinc-300 dark:border-zinc-700 text-zinc-500 dark:text-zinc-400'
                    }`}
                  >
                    Node {nodeOk ? '就绪' : '未检测到'}
                  </span>
                  <span
                    className={`rounded-md px-2 py-0.5 border ${
                      proxyOn
                        ? 'border-sky-500/25 bg-sky-500/10 text-sky-700 dark:text-sky-300'
                        : 'border-zinc-300 dark:border-zinc-700 text-zinc-500 dark:text-zinc-400'
                    }`}
                    title={runtime?.proxy?.proxyHost || ''}
                  >
                    代理 {proxyOn ? runtime?.proxy?.proxyHost : '未开启'}
                  </span>
                </div>
              </div>
              <div className="flex items-center gap-3 text-xs font-medium">
                <Link href="/settings?tab=proxy" className="text-indigo-600 dark:text-indigo-400 hover:underline">
                  代理设置
                </Link>
                <Link href="/diagnostic" className="text-zinc-600 dark:text-zinc-400 hover:underline">
                  接口诊断
                </Link>
              </div>
            </div>
          </div>

          {/* 底部精简提示条：可选翻译/AI 说明 + 第一个视频测试 */}
          <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5 rounded-xl border border-zinc-200/70 dark:border-zinc-800/80 bg-zinc-50/80 dark:bg-zinc-900/40 px-3.5 py-2.5 text-xs text-zinc-600 dark:text-zinc-400">
            <div className="space-y-1">
              <div className="flex items-center gap-1.5">
                <Sparkles className="w-3.5 h-3.5 text-indigo-500 flex-shrink-0" />
                <span>
                  <strong className="text-zinc-800 dark:text-zinc-200">可选高级项：</strong>
                  翻译 API（DeepLX / OpenAI 兼容 / DeepSeek）与 AI 元数据（Gemini）默认无需配置，开箱即用免费翻译（Google / MyMemory 自动回退）与原视频信息兜底。
                </span>
                <Link href="/settings?tab=ai" className="whitespace-nowrap text-indigo-600 dark:text-indigo-400 hover:underline">
                  按需配置
                </Link>
              </div>
              <div className="flex items-center gap-1.5">
                <Rocket className="w-3.5 h-3.5 text-emerald-500 flex-shrink-0" />
                <span>
                  {videoTotal > 0 ? `已提交 ${videoTotal} 个视频任务；` : '提交一个测试链接验证全流程；'}
                  {runtime?.auto_upload
                    ? '当前已开启自动投稿，准备完成后将按计划自动发布。'
                    : '当前为手动投稿模式（auto_upload = false），处理完成后会停在就绪态方便人工确认。'}
                </span>
              </div>
            </div>
            <button
              type="button"
              onClick={focusSubmitInput}
              className="self-start sm:self-center whitespace-nowrap inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white px-3 py-1.5 text-xs font-medium transition-colors"
            >
              提交测试视频
              <ArrowRight className="w-3.5 h-3.5" />
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
