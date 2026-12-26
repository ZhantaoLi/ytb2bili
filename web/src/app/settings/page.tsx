"use client";

import { ChangeEvent, useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertCircle,
  CheckCircle2,
  Cookie,
  Globe,
  HardDrive,
  RefreshCw,
  Save,
  Search,
  Settings,
  Sparkles,
  Trash2,
  Tv,
  Upload,
} from 'lucide-react';
import { apiFetch } from '@/lib/api';

type SettingsTab = 'general' | 'cookies' | 'proxy' | 'ai' | 'bilibili' | 'storage';

interface ApiEnvelope<T> {
  code: number;
  message?: string;
  data?: T;
}

interface Notice {
  type: 'success' | 'error' | 'info';
  text: string;
}

interface CookiesStatus {
  exists: boolean;
  path: string;
  target_path: string;
  source: string;
  format: string;
  cookie_count: number;
  has_auth_cookies: boolean;
  auth_cookie_names: string[];
  updated_at?: string;
  size_bytes: number;
  priority_override: boolean;
  cookie_fallback_browser?: string;
  detected_browser?: string;
}

interface ProxyConfig {
  useProxy: boolean;
  proxyHost: string;
}

interface ProxyTestResult {
  reachable: boolean;
  proxy_host: string;
  status_code?: number;
  latency_ms: number;
  error?: string;
}

interface DeepSeekConfig {
  enabled: boolean;
  api_key: string;
  has_api_key?: boolean;
  model: string;
  endpoint: string;
  timeout: number;
  max_tokens: number;
}

interface OpenAIConfig {
  enabled: boolean;
  provider: string;
  api_key: string;
  has_api_key: boolean;
  base_url: string;
  model: string;
  timeout: number;
  max_tokens: number;
  temperature: number;
}

interface DeepLXConfig {
  enabled: boolean;
  endpoint: string;
  source_lang: string;
  target_lang: string;
  timeout: number;
}

interface GeminiConfig {
  enabled: boolean;
  api_key: string;
  has_api_key: boolean;
  model: string;
  timeout: number;
  max_tokens: number;
  use_for_metadata: boolean;
  analyze_video: boolean;
  video_sample_frames: number;
}

interface WhisperConfig {
  enabled: boolean;
  provider?: string;
  api_base_url?: string;
  api_key?: string;
  has_api_key?: boolean;
  model?: string;
  binary_path?: string;
  language: string;
  model_path: string;
  threads: number;
  skip_on_no_subtitle?: boolean;
}

interface BilibiliConfig {
  copyright: number;
  source: string;
  no_reprint: number;
  use_original_title: boolean;
  use_original_desc: boolean;
  custom_title_template: string;
  custom_desc_template: string;
  tid: number;
  dynamic: string;
  open_elec: number;
  selection_reserve: number;
  up_selection_reply: number;
  up_close_reply: number;
  up_close_reward: number;
  subtitle_upload_delay_minutes?: number;
}

interface StoragePolicyConfig {
  auto_clean_temp_audio: boolean;
  auto_clean_uploaded_video: boolean;
  retention_days: number;
}

interface VideoStorageItem {
  video_id: string;
  title?: string;
  status?: string;
  dir: string;
  total_bytes: number;
  video_bytes: number;
  temp_bytes: number;
  other_bytes: number;
  can_clean_temp: boolean;
  can_clean_video: boolean;
}

interface StorageUsageReport {
  root_dir: string;
  total_bytes: number;
  video_bytes: number;
  temp_bytes: number;
  other_bytes: number;
  reclaimable_temp_bytes: number;
  reclaimable_video_bytes: number;
  video_count: number;
  items: VideoStorageItem[];
}

interface StorageDataEnvelope {
  config: StoragePolicyConfig;
  usage: StorageUsageReport;
}

interface BilibiliCategory {
  id: number;
  name: string;
  desc?: string;
  children?: BilibiliCategory[];
}

interface CategoryListResponse {
  typelist: BilibiliCategory[];
  source?: string;
  fallback_reason?: string;
}

const TABS: { id: SettingsTab; label: string; icon: typeof Settings }[] = [
  { id: 'general', label: '基础与字幕', icon: Settings },
  { id: 'cookies', label: 'YouTube Cookies', icon: Cookie },
  { id: 'proxy', label: '代理设置', icon: Globe },
  { id: 'ai', label: '翻译与 AI', icon: Sparkles },
  { id: 'bilibili', label: 'B 站投稿默认', icon: Tv },
  { id: 'storage', label: '存储与清理', icon: HardDrive },
];

async function readEnvelope<T>(res: Response): Promise<ApiEnvelope<T>> {
  try {
    return await res.json();
  } catch {
    return { code: res.status, message: res.statusText || '请求失败' };
  }
}

function Toggle({
  checked,
  onChange,
  disabled,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer items-center rounded-full border transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
        checked
          ? 'border-indigo-500/70 bg-indigo-600'
          : 'border-zinc-300 bg-zinc-200 dark:border-zinc-700 dark:bg-zinc-800'
      }`}
    >
      <span
        className={`inline-block h-4 w-4 transform rounded-full bg-white shadow transition-transform ${
          checked ? 'translate-x-6' : 'translate-x-1'
        }`}
      />
    </button>
  );
}

export default function SettingsPage() {
  const [activeTab, setActiveTab] = useState<SettingsTab>('general');
  const [loading, setLoading] = useState(true);
  const [savingKey, setSavingKey] = useState<string | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);

  const [autoUpload, setAutoUpload] = useState(false);
  const [whisper, setWhisper] = useState<WhisperConfig>({
    enabled: true,
    provider: 'bcut',
    api_base_url: '',
    api_key: '',
    has_api_key: false,
    model: '',
    binary_path: '',
    language: 'en',
    model_path: '',
    threads: 0,
    skip_on_no_subtitle: false,
  });
  const [whisperKeyDraft, setWhisperKeyDraft] = useState('');

  const [cookiesStatus, setCookiesStatus] = useState<CookiesStatus | null>(null);
  const [cookiesInput, setCookiesInput] = useState('');
  const [cookieFallbackBrowser, setCookieFallbackBrowser] = useState('auto');

  const [storagePolicy, setStoragePolicy] = useState<StoragePolicyConfig>({
    auto_clean_temp_audio: true,
    auto_clean_uploaded_video: false,
    retention_days: 0,
  });
  const [storageUsage, setStorageUsage] = useState<StorageUsageReport | null>(null);

  const [proxy, setProxy] = useState<ProxyConfig>({ useProxy: false, proxyHost: '' });
  const [proxyTest, setProxyTest] = useState<ProxyTestResult | null>(null);
  const [testingProxy, setTestingProxy] = useState(false);

  const [deepseek, setDeepseek] = useState<DeepSeekConfig>({
    enabled: false,
    api_key: '',
    model: 'deepseek-chat',
    endpoint: 'https://api.deepseek.com',
    timeout: 60,
    max_tokens: 4000,
  });
  const [deepseekKeyDraft, setDeepseekKeyDraft] = useState('');
  const [clearDeepseekKey, setClearDeepseekKey] = useState(false);

  const [openai, setOpenai] = useState<OpenAIConfig>({
    enabled: false,
    provider: 'local',
    api_key: '',
    has_api_key: false,
    base_url: 'http://127.0.0.1:11434/v1',
    model: 'qwen2.5:7b',
    timeout: 60,
    max_tokens: 4000,
    temperature: 0.7,
  });
  const [openaiKeyDraft, setOpenaiKeyDraft] = useState('');
  const [clearOpenaiKey, setClearOpenaiKey] = useState(false);

  const [deeplx, setDeeplx] = useState<DeepLXConfig>({
    enabled: false,
    endpoint: '',
    source_lang: 'EN',
    target_lang: 'ZH',
    timeout: 30,
  });

  const [gemini, setGemini] = useState<GeminiConfig>({
    enabled: false,
    api_key: '',
    has_api_key: false,
    model: 'gemini-2.5-flash',
    timeout: 120,
    max_tokens: 8000,
    use_for_metadata: false,
    analyze_video: true,
    video_sample_frames: 0,
  });
  const [geminiKeyDraft, setGeminiKeyDraft] = useState('');
  const [clearGeminiKey, setClearGeminiKey] = useState(false);

  const [bilibili, setBilibili] = useState<BilibiliConfig>({
    copyright: 2,
    source: '',
    no_reprint: 0,
    use_original_title: false,
    use_original_desc: false,
    custom_title_template: '',
    custom_desc_template: '',
    tid: 122,
    dynamic: '',
    open_elec: 0,
    selection_reserve: 0,
    up_selection_reply: 0,
    up_close_reply: 0,
    up_close_reward: 1,
    subtitle_upload_delay_minutes: 60,
  });
  const [categories, setCategories] = useState<BilibiliCategory[]>([]);
  const [categorySource, setCategorySource] = useState<string>('');
  const [selectedParentId, setSelectedParentId] = useState<number>(0);
  const [categoryQuery, setCategoryQuery] = useState('');
  const [refreshingCategories, setRefreshingCategories] = useState(false);

  const showNotice = (type: Notice['type'], text: string) => {
    setNotice({ type, text });
  };

  const loadCategories = useCallback(async (forceRefresh = false) => {
    if (forceRefresh) setRefreshingCategories(true);
    try {
      const res = await apiFetch(forceRefresh ? '/category/list?refresh=1' : '/category/list');
      const env = await readEnvelope<CategoryListResponse>(res);
      if (env.code === 200 && env.data && Array.isArray(env.data.typelist)) {
        setCategories(env.data.typelist);
        setCategorySource(env.data.source || '');
      }
    } catch {
      // 保留已有分区列表
    } finally {
      if (forceRefresh) setRefreshingCategories(false);
    }
  }, []);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [
        autoRes,
        whisperRes,
        cookiesRes,
        proxyRes,
        dsRes,
        oaiRes,
        dlxRes,
        gemRes,
        biliRes,
        catRes,
        storageRes,
      ] = await Promise.all([
        apiFetch('/config/auto-upload'),
        apiFetch('/config/whisper'),
        apiFetch('/config/youtube-cookies'),
        apiFetch('/config/proxy'),
        apiFetch('/config/deepseek'),
        apiFetch('/config/openai'),
        apiFetch('/config/deeplx'),
        apiFetch('/config/gemini'),
        apiFetch('/config/bilibili'),
        apiFetch('/category/list'),
        apiFetch('/config/storage'),
      ]);

      const [autoEnv, whisperEnv, cookiesEnv, proxyEnv, dsEnv, oaiEnv, dlxEnv, gemEnv, biliEnv, catEnv, storageEnv] =
        await Promise.all([
          readEnvelope<{ enabled: boolean }>(autoRes),
          readEnvelope<WhisperConfig>(whisperRes),
          readEnvelope<CookiesStatus>(cookiesRes),
          readEnvelope<ProxyConfig>(proxyRes),
          readEnvelope<DeepSeekConfig>(dsRes),
          readEnvelope<OpenAIConfig>(oaiRes),
          readEnvelope<DeepLXConfig>(dlxRes),
          readEnvelope<GeminiConfig>(gemRes),
          readEnvelope<BilibiliConfig>(biliRes),
          readEnvelope<CategoryListResponse>(catRes),
          readEnvelope<StorageDataEnvelope>(storageRes),
        ]);

      const failed: string[] = [];
      if (autoEnv.code === 200 && autoEnv.data) setAutoUpload(Boolean(autoEnv.data.enabled));
      else failed.push('自动上传');
      if (whisperEnv.code === 200 && whisperEnv.data) setWhisper(whisperEnv.data);
      else failed.push('字幕配置');
      if (cookiesEnv.code === 200 && cookiesEnv.data) {
        setCookiesStatus(cookiesEnv.data);
        setCookieFallbackBrowser(cookiesEnv.data.cookie_fallback_browser || 'auto');
      }
      else failed.push('YouTube Cookies');
      if (proxyEnv.code === 200 && proxyEnv.data) setProxy(proxyEnv.data);
      else failed.push('代理设置');
      if (dsEnv.code === 200 && dsEnv.data) setDeepseek(dsEnv.data);
      else failed.push('DeepSeek');
      if (oaiEnv.code === 200 && oaiEnv.data) setOpenai(oaiEnv.data);
      else failed.push('OpenAI 兼容');
      if (dlxEnv.code === 200 && dlxEnv.data) setDeeplx(dlxEnv.data);
      else failed.push('DeepLX');
      if (gemEnv.code === 200 && gemEnv.data) setGemini(gemEnv.data);
      else failed.push('Gemini');
      if (biliEnv.code === 200 && biliEnv.data) setBilibili(biliEnv.data);
      else failed.push('B 站默认配置');
      if (catEnv.code === 200 && catEnv.data && Array.isArray(catEnv.data.typelist)) {
        setCategories(catEnv.data.typelist);
        setCategorySource(catEnv.data.source || '');
      } else {
        failed.push('B 站分区列表');
      }
      if (storageEnv.code === 200 && storageEnv.data) {
        setStoragePolicy(storageEnv.data.config);
        setStorageUsage(storageEnv.data.usage);
      } else {
        failed.push('存储与清理策略');
      }
      if (failed.length > 0) {
        showNotice('error', `部分配置加载失败：${failed.join('、')}`);
      }
    } catch {
      showNotice('error', '读取配置失败，请检查后端服务状态');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (typeof window !== 'undefined') {
      const tabParam = new URLSearchParams(window.location.search).get('tab');
      if (tabParam && TABS.some((t) => t.id === tabParam)) {
        setActiveTab(tabParam as SettingsTab);
      }
    }
    loadAll();
  }, [loadAll]);

  const flatCategories = useMemo(() => {
    const items: { parentId: number; parentName: string; id: number; name: string; desc?: string }[] = [];
    for (const parent of categories) {
      if (Array.isArray(parent.children) && parent.children.length > 0) {
        for (const child of parent.children) {
          items.push({
            parentId: parent.id,
            parentName: parent.name,
            id: child.id,
            name: child.name,
            desc: child.desc,
          });
        }
      } else {
        items.push({
          parentId: parent.id,
          parentName: parent.name,
          id: parent.id,
          name: parent.name,
          desc: parent.desc,
        });
      }
    }
    return items;
  }, [categories]);

  const matchedCategory = useMemo(
    () => flatCategories.find((item) => item.id === bilibili.tid) || null,
    [flatCategories, bilibili.tid]
  );

  useEffect(() => {
    if (matchedCategory) {
      setSelectedParentId(matchedCategory.parentId);
    } else if (categories.length > 0 && selectedParentId === 0) {
      setSelectedParentId(categories[0].id);
    }
  }, [matchedCategory, categories, selectedParentId]);

  const activeParent = useMemo(
    () => categories.find((c) => c.id === selectedParentId) || categories[0] || null,
    [categories, selectedParentId]
  );

  const filteredCategoryMatches = useMemo(() => {
    const q = categoryQuery.trim().toLowerCase();
    if (!q) return [];
    return flatCategories
      .filter(
        (item) =>
          item.name.toLowerCase().includes(q) ||
          item.parentName.toLowerCase().includes(q) ||
          String(item.id).includes(q)
      )
      .slice(0, 12);
  }, [flatCategories, categoryQuery]);

  const handleToggleAutoUpload = async (next: boolean) => {
    setSavingKey('auto-upload');
    setNotice(null);
    const prev = autoUpload;
    setAutoUpload(next);
    try {
      const res = await apiFetch('/config/auto-upload', {
        method: 'PUT',
        body: JSON.stringify({ enabled: next }),
      });
      const env = await readEnvelope<{ enabled: boolean }>(res);
      if (!res.ok || env.code !== 200) {
        setAutoUpload(prev);
        showNotice('error', env.message || '保存自动上传开关失败');
      } else {
        showNotice('success', next ? '已开启自动上传（热生效）' : '已关闭自动上传（热生效）');
      }
    } catch {
      setAutoUpload(prev);
      showNotice('error', '保存失败，请检查后端服务');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveWhisper = async () => {
    setSavingKey('whisper');
    setNotice(null);
    try {
      const payload: Record<string, unknown> = {
        enabled: whisper.enabled,
        provider: whisper.provider || 'bcut',
        api_base_url: whisper.api_base_url || '',
        model: whisper.model || '',
        binary_path: whisper.binary_path || '',
        model_path: whisper.model_path || '',
        threads: Number(whisper.threads) || 0,
        language: whisper.language,
        skip_on_no_subtitle: Boolean(whisper.skip_on_no_subtitle),
      };
      if (whisperKeyDraft.trim()) {
        payload.api_key = whisperKeyDraft.trim();
      }
      const res = await apiFetch('/config/whisper', {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
      const env = await readEnvelope<WhisperConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存字幕与 ASR 配置失败');
        return;
      }
      setWhisper(env.data);
      setWhisperKeyDraft('');
      showNotice('success', env.message || '字幕与 ASR 配置已保存');
    } catch {
      showNotice('error', '保存失败，请检查后端服务');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveCookieFallback = async (browser: string) => {
    setCookieFallbackBrowser(browser);
    setSavingKey('cookie-fallback');
    setNotice(null);
    try {
      const res = await apiFetch('/config/youtube-cookies/fallback', {
        method: 'PUT',
        body: JSON.stringify({ browser }),
      });
      const env = await readEnvelope<CookiesStatus>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存浏览器回退策略失败');
        return;
      }
      setCookiesStatus(env.data);
      showNotice('success', env.message || '浏览器 Cookie 回退策略已保存');
    } catch {
      showNotice('error', '保存浏览器回退策略失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveStoragePolicy = async () => {
    setSavingKey('storage-policy');
    setNotice(null);
    try {
      const res = await apiFetch('/config/storage', {
        method: 'PUT',
        body: JSON.stringify({
          auto_clean_temp_audio: storagePolicy.auto_clean_temp_audio,
          auto_clean_uploaded_video: storagePolicy.auto_clean_uploaded_video,
          retention_days: Math.max(0, Number(storagePolicy.retention_days) || 0),
        }),
      });
      const env = await readEnvelope<StoragePolicyConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存存储策略失败');
        return;
      }
      setStoragePolicy(env.data);
      showNotice('success', env.message || '存储清理策略已保存');
    } catch {
      showNotice('error', '保存存储策略失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleCleanupStorage = async (scope: 'temp' | 'uploaded_videos', videoId?: string) => {
    if (scope === 'uploaded_videos' && !confirm('确定要清理已上传(300/399/400)任务的本地原始视频文件吗？清理后不可恢复（字幕文件会保留）。')) {
      return;
    }
    setSavingKey(`cleanup-${scope}-${videoId || 'all'}`);
    setNotice(null);
    try {
      const res = await apiFetch('/config/storage/cleanup', {
        method: 'POST',
        body: JSON.stringify({ scope, video_id: videoId || '' }),
      });
      const env = await readEnvelope<{ usage?: StorageUsageReport }>(res);
      if (!res.ok || env.code !== 200) {
        showNotice('error', env.message || '清理失败');
        return;
      }
      if (env.data?.usage) {
        setStorageUsage(env.data.usage);
      }
      showNotice('success', env.message || '清理完成');
    } catch {
      showNotice('error', '清理请求失败');
    } finally {
      setSavingKey(null);
    }
  };

  const formatBytes = (bytes: number) => {
    if (!bytes || bytes <= 0) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB'];
    const idx = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
    return `${(bytes / Math.pow(1024, idx)).toFixed(idx === 0 ? 0 : 2)} ${units[idx]}`;
  };

  const handleCookieFileSelect = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const text = await file.text();
      setCookiesInput(text);
      showNotice('info', `已读取文件 ${file.name}（点击「保存 Cookies」写入服务器）`);
    } catch {
      showNotice('error', '读取文件失败');
    } finally {
      e.target.value = '';
    }
  };

  const handleSaveCookies = async () => {
    if (!cookiesInput.trim()) {
      showNotice('error', '请先粘贴 Cookies 内容或选择文件');
      return;
    }
    setSavingKey('cookies');
    setNotice(null);
    try {
      const res = await apiFetch('/config/youtube-cookies', {
        method: 'PUT',
        body: JSON.stringify({ content: cookiesInput }),
      });
      const env = await readEnvelope<CookiesStatus>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存 Cookies 失败');
        return;
      }
      setCookiesStatus(env.data);
      setCookiesInput('');
      showNotice('success', env.message || 'YouTube Cookies 已保存');
    } catch {
      showNotice('error', '保存 Cookies 失败，请检查后端服务');
    } finally {
      setSavingKey(null);
    }
  };

  const handleDeleteCookies = async () => {
    if (!window.confirm('确定删除服务器上的 cookies.txt 吗？')) return;
    setSavingKey('cookies-delete');
    setNotice(null);
    try {
      const res = await apiFetch('/config/youtube-cookies', { method: 'DELETE' });
      const env = await readEnvelope<CookiesStatus>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '清除 Cookies 失败');
        return;
      }
      setCookiesStatus(env.data);
      showNotice('success', env.message || '已清除 cookies.txt');
    } catch {
      showNotice('error', '清除 Cookies 失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveProxy = async () => {
    setSavingKey('proxy');
    setNotice(null);
    try {
      const res = await apiFetch('/config/proxy', {
        method: 'PUT',
        body: JSON.stringify(proxy),
      });
      const env = await readEnvelope<ProxyConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存代理配置失败');
        return;
      }
      setProxy(env.data);
      showNotice('success', '代理配置已保存并热生效');
    } catch {
      showNotice('error', '保存代理配置失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleTestProxy = async () => {
    setTestingProxy(true);
    setProxyTest(null);
    setNotice(null);
    try {
      const res = await apiFetch('/config/proxy/test', {
        method: 'POST',
        body: JSON.stringify({ proxyHost: proxy.proxyHost }),
      });
      const env = await readEnvelope<ProxyTestResult>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '代理测试失败');
        return;
      }
      setProxyTest(env.data);
    } catch {
      showNotice('error', '代理测试请求失败');
    } finally {
      setTestingProxy(false);
    }
  };

  const handleSaveDeepSeek = async () => {
    setSavingKey('deepseek');
    setNotice(null);
    try {
      const payload: Record<string, unknown> = {
        enabled: deepseek.enabled,
        model: deepseek.model,
        endpoint: deepseek.endpoint,
        timeout: Number(deepseek.timeout) || 60,
        max_tokens: Number(deepseek.max_tokens) || 4000,
      };
      if (clearDeepseekKey) {
        payload.api_key = '';
      } else if (deepseekKeyDraft.trim()) {
        payload.api_key = deepseekKeyDraft.trim();
      }
      const res = await apiFetch('/config/deepseek', {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
      const env = await readEnvelope<DeepSeekConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存 DeepSeek 配置失败');
        return;
      }
      setDeepseek(env.data);
      setDeepseekKeyDraft('');
      setClearDeepseekKey(false);
      showNotice('success', 'DeepSeek 配置已保存并热生效');
    } catch {
      showNotice('error', '保存 DeepSeek 配置失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveOpenAI = async () => {
    setSavingKey('openai');
    setNotice(null);
    try {
      const payload: Record<string, unknown> = {
        enabled: openai.enabled,
        provider: openai.provider,
        base_url: openai.base_url,
        model: openai.model,
        timeout: Number(openai.timeout) || 60,
        max_tokens: Number(openai.max_tokens) || 4000,
        temperature: Number(openai.temperature),
      };
      if (clearOpenaiKey) {
        payload.api_key = '';
      } else if (openaiKeyDraft.trim()) {
        payload.api_key = openaiKeyDraft.trim();
      }
      const res = await apiFetch('/config/openai', {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
      const env = await readEnvelope<OpenAIConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存 OpenAI 兼容配置失败');
        return;
      }
      setOpenai(env.data);
      setOpenaiKeyDraft('');
      setClearOpenaiKey(false);
      showNotice('success', 'OpenAI 兼容配置已保存并热生效');
    } catch {
      showNotice('error', '保存 OpenAI 兼容配置失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveDeepLX = async () => {
    setSavingKey('deeplx');
    setNotice(null);
    try {
      const res = await apiFetch('/config/deeplx', {
        method: 'PUT',
        body: JSON.stringify({
          ...deeplx,
          timeout: Number(deeplx.timeout) || 30,
        }),
      });
      const env = await readEnvelope<DeepLXConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存 DeepLX 配置失败');
        return;
      }
      setDeeplx(env.data);
      showNotice('success', 'DeepLX 配置已保存并热生效');
    } catch {
      showNotice('error', '保存 DeepLX 配置失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveGemini = async () => {
    setSavingKey('gemini');
    setNotice(null);
    try {
      const payload: Record<string, unknown> = {
        enabled: gemini.enabled,
        model: gemini.model,
        timeout: Number(gemini.timeout) || 120,
        max_tokens: Number(gemini.max_tokens) || 8000,
        use_for_metadata: gemini.use_for_metadata,
        analyze_video: gemini.analyze_video,
      };
      if (clearGeminiKey) {
        payload.api_key = '';
      } else if (geminiKeyDraft.trim()) {
        payload.api_key = geminiKeyDraft.trim();
      }
      const res = await apiFetch('/config/gemini', {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
      const env = await readEnvelope<GeminiConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存 Gemini 配置失败');
        return;
      }
      setGemini(env.data);
      setGeminiKeyDraft('');
      setClearGeminiKey(false);
      showNotice('success', 'Gemini 配置已保存并热生效');
    } catch {
      showNotice('error', '保存 Gemini 配置失败');
    } finally {
      setSavingKey(null);
    }
  };

  const handleSaveBilibili = async () => {
    const parsedTid = Number(bilibili.tid);
    if (!Number.isInteger(parsedTid) || parsedTid <= 0) {
      showNotice('error', '请选择有效的 B 站投稿分区（分区 ID 必须为正整数）');
      return;
    }

    setSavingKey('bilibili');
    setNotice(null);
    try {
      const res = await apiFetch('/config/bilibili', {
        method: 'PUT',
        body: JSON.stringify({
          copyright: bilibili.copyright,
          source: bilibili.source,
          no_reprint: bilibili.no_reprint,
          custom_title_template: bilibili.custom_title_template,
          custom_desc_template: bilibili.custom_desc_template,
          tid: parsedTid,
          dynamic: bilibili.dynamic,
          open_elec: bilibili.open_elec,
          selection_reserve: Number(bilibili.selection_reserve) || 0,
          up_selection_reply: bilibili.up_selection_reply,
          up_close_reply: bilibili.up_close_reply,
          up_close_reward: bilibili.up_close_reward,
          subtitle_upload_delay_minutes: Math.max(0, Number(bilibili.subtitle_upload_delay_minutes ?? 60)),
        }),
      });
      const env = await readEnvelope<BilibiliConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存 B 站默认配置失败');
        return;
      }
      setBilibili(env.data);
      showNotice('success', 'B 站投稿默认配置已保存并热生效');
    } catch {
      showNotice('error', '保存 B 站默认配置失败');
    } finally {
      setSavingKey(null);
    }
  };

  return (
    <div className="space-y-5">
      {/* Header + Tabs */}
      <div className="glass-panel rounded-2xl overflow-hidden">
        <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 p-4 md:p-6 border-b border-zinc-200/70 dark:border-zinc-800/80">
          <div className="flex items-center space-x-3">
            <Settings className="w-5 h-5 text-zinc-600 dark:text-zinc-400" />
            <div>
              <h2 className="text-base md:text-lg font-semibold text-zinc-900 dark:text-zinc-100">系统设置</h2>
              <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">所有配置写入 config.toml / cookies.txt 并热生效，无需重启服务</p>
            </div>
          </div>
          <button
            type="button"
            onClick={loadAll}
            disabled={loading}
            className="inline-flex items-center gap-1.5 self-start sm:self-auto px-3 py-1.5 rounded-lg border border-zinc-300 dark:border-zinc-700 text-xs font-medium text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800 transition-colors disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新配置
          </button>
        </div>

        <div className="flex gap-1.5 overflow-x-auto px-4 md:px-6 py-3 bg-zinc-50/70 dark:bg-zinc-900/40">
          {TABS.map((tab) => {
            const Icon = tab.icon;
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => {
                  setActiveTab(tab.id);
                  setNotice(null);
                }}
                className={`inline-flex items-center gap-1.5 whitespace-nowrap px-3.5 py-2 rounded-xl text-xs font-medium transition-colors ${
                  active
                    ? 'bg-indigo-50 text-indigo-700 ring-1 ring-inset ring-indigo-200/70 dark:bg-white/[0.1] dark:text-white dark:ring-white/[0.08]'
                    : 'text-zinc-600 dark:text-zinc-400 hover:bg-zinc-200/70 dark:hover:bg-white/[0.05]'
                }`}
              >
                <Icon className="w-3.5 h-3.5" />
                {tab.label}
              </button>
            );
          })}
        </div>
      </div>

      {/* Notice */}
      {notice && (
        <div
          className={`flex items-start gap-2.5 rounded-xl border px-4 py-3 text-sm ${
            notice.type === 'success'
              ? 'border-emerald-200 bg-emerald-50/90 text-emerald-800 dark:border-emerald-500/25 dark:bg-emerald-500/10 dark:text-emerald-300'
              : notice.type === 'error'
              ? 'border-rose-200 bg-rose-50/90 text-rose-800 dark:border-rose-500/25 dark:bg-rose-500/10 dark:text-rose-300'
              : 'border-indigo-200 bg-indigo-50/90 text-indigo-800 dark:border-indigo-500/25 dark:bg-indigo-500/10 dark:text-indigo-300'
          }`}
        >
          {notice.type === 'error' ? (
            <AlertCircle className="w-4 h-4 mt-0.5 flex-shrink-0" />
          ) : (
            <CheckCircle2 className="w-4 h-4 mt-0.5 flex-shrink-0" />
          )}
          <span>{notice.text}</span>
        </div>
      )}

      {loading ? (
        <div className="glass-panel rounded-2xl p-10 text-center text-sm text-zinc-500 dark:text-zinc-400">
          正在加载配置...
        </div>
      ) : (
        <>
          {/* GENERAL */}
          {activeTab === 'general' && (
            <div className="space-y-4">
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Upload</div>
                  <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">上传策略</h3>
                </div>
                <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4">
                  <div>
                    <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">自动上传</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
                      开启后，准备就绪的视频由调度器每小时自动投稿到 B 站；关闭则停在就绪态（200），需手动上传。
                    </div>
                  </div>
                  <Toggle
                    checked={autoUpload}
                    disabled={savingKey === 'auto-upload'}
                    onChange={handleToggleAutoUpload}
                  />
                </div>
              </div>

              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Subtitles & ASR</div>
                  <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">字幕识别与多语种 ASR 后端</h3>
                </div>
                <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4">
                  <div>
                    <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">启用字幕与 ASR 分支</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
                      开启时优先拉取 YouTube 原生字幕，缺失时按下方 ASR 后端回退转录；关闭时仅依赖数据库已有字幕 JSON。
                    </div>
                  </div>
                  <Toggle
                    checked={whisper.enabled}
                    onChange={(v) => setWhisper((s) => ({ ...s, enabled: v }))}
                  />
                </div>

                <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4">
                  <div>
                    <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">无可用字幕时自动跳过 ASR 继续准备</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
                      适用于风景、纯音乐、白噪音等无对白视频；找不到原生字幕且 ASR 不可用或不匹配时自动标记为 skipped，继续生成封面与元数据进入就绪态。
                    </div>
                  </div>
                  <Toggle
                    checked={Boolean(whisper.skip_on_no_subtitle)}
                    onChange={(v) => setWhisper((s) => ({ ...s, skip_on_no_subtitle: v }))}
                  />
                </div>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">ASR 回退引擎</label>
                    <select
                      value={whisper.provider || 'bcut'}
                      onChange={(e) => setWhisper((s) => ({ ...s, provider: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm form-input"
                    >
                      <option value="bcut">B 站必剪 ASR（免费，仅中文语音）</option>
                      <option value="whisper_api">OpenAI 兼容 Whisper API（多语种：Groq / SiliconFlow / OpenAI）</option>
                      <option value="whisper_cli">本地 whisper.cpp / whisper-cli（多语种离线）</option>
                      <option value="none">禁用 ASR 回退（仅用原生字幕，无字幕自动跳过）</option>
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">默认语言</label>
                    <input
                      type="text"
                      value={whisper.language}
                      onChange={(e) => setWhisper((s) => ({ ...s, language: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm form-input"
                      placeholder="auto / en / zh / ja / ko"
                    />
                  </div>
                </div>

                {(whisper.provider === 'whisper_api') && (
                  <div className="grid grid-cols-1 md:grid-cols-3 gap-3 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-zinc-50/60 dark:bg-zinc-900/40 p-4">
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1">API Base URL</label>
                      <input
                        type="text"
                        value={whisper.api_base_url || ''}
                        onChange={(e) => setWhisper((s) => ({ ...s, api_base_url: e.target.value }))}
                        className="w-full rounded-lg px-3 py-2 text-xs font-mono form-input"
                        placeholder="https://api.groq.com/openai/v1"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1">
                        API Key {whisper.has_api_key ? `（已保存: ${whisper.api_key}）` : ''}
                      </label>
                      <input
                        type="password"
                        value={whisperKeyDraft}
                        onChange={(e) => setWhisperKeyDraft(e.target.value)}
                        className="w-full rounded-lg px-3 py-2 text-xs font-mono form-input"
                        placeholder="留空保持不变"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1">模型名</label>
                      <input
                        type="text"
                        value={whisper.model || ''}
                        onChange={(e) => setWhisper((s) => ({ ...s, model: e.target.value }))}
                        className="w-full rounded-lg px-3 py-2 text-xs font-mono form-input"
                        placeholder="whisper-large-v3-turbo"
                      />
                    </div>
                  </div>
                )}

                {(whisper.provider === 'whisper_cli') && (
                  <div className="grid grid-cols-1 md:grid-cols-3 gap-3 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-zinc-50/60 dark:bg-zinc-900/40 p-4">
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1">whisper-cli 路径（留空查 PATH）</label>
                      <input
                        type="text"
                        value={whisper.binary_path || ''}
                        onChange={(e) => setWhisper((s) => ({ ...s, binary_path: e.target.value }))}
                        className="w-full rounded-lg px-3 py-2 text-xs font-mono form-input"
                        placeholder="/usr/local/bin/whisper-cli"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1">本地模型文件路径</label>
                      <input
                        type="text"
                        value={whisper.model_path || ''}
                        onChange={(e) => setWhisper((s) => ({ ...s, model_path: e.target.value }))}
                        className="w-full rounded-lg px-3 py-2 text-xs font-mono form-input"
                        placeholder="/models/ggml-medium.bin"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1">线程数（0=默认）</label>
                      <input
                        type="number"
                        min={0}
                        value={whisper.threads || 0}
                        onChange={(e) => setWhisper((s) => ({ ...s, threads: Number(e.target.value) || 0 }))}
                        className="w-full rounded-lg px-3 py-2 text-xs font-mono form-input"
                      />
                    </div>
                  </div>
                )}

                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveWhisper}
                    disabled={savingKey === 'whisper'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'whisper' ? '保存中...' : '保存字幕与 ASR 配置'}
                  </button>
                </div>
              </div>
            </div>
          )}

          {/* COOKIES */}
          {activeTab === 'cookies' && (
            <div className="glass-panel rounded-2xl p-5 space-y-5">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Authentication</div>
                  <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">YouTube Cookies</h3>
                  <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-1">
                    界面仅展示状态元数据，不会把已有 Cookie 值回传到浏览器。支持直接粘贴 Netscape 7 列格式或单行 HTTP Cookie 请求头（保存时自动转换）。
                  </p>
                </div>
                {cookiesStatus?.exists && (
                  <button
                    type="button"
                    onClick={handleDeleteCookies}
                    disabled={savingKey === 'cookies-delete'}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-rose-300 dark:border-rose-500/30 text-xs font-medium text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-500/10 transition-colors disabled:opacity-50"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    清除 cookies.txt
                  </button>
                )}
              </div>

              <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
                <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">状态</div>
                  <div className={`mt-1.5 text-sm font-semibold ${cookiesStatus?.exists ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'}`}>
                    {cookiesStatus?.exists ? '已配置' : '未配置'}
                  </div>
                </div>
                <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">格式</div>
                  <div className="mt-1.5 text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                    {cookiesStatus?.format === 'netscape'
                      ? 'Netscape'
                      : cookiesStatus?.format === 'header'
                      ? '请求头'
                      : cookiesStatus?.format === 'invalid'
                      ? '无效'
                      : '--'}
                  </div>
                </div>
                <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Cookie 条数</div>
                  <div className="mt-1.5 text-sm font-semibold text-zinc-900 dark:text-zinc-100">
                    {cookiesStatus?.exists ? cookiesStatus.cookie_count : 0}
                  </div>
                </div>
                <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">登录态字段</div>
                  <div className={`mt-1.5 text-sm font-semibold ${cookiesStatus?.has_auth_cookies ? 'text-emerald-600 dark:text-emerald-400' : 'text-zinc-500 dark:text-zinc-400'}`}>
                    {cookiesStatus?.has_auth_cookies ? `${cookiesStatus.auth_cookie_names.length} 项命中` : '未检测到'}
                  </div>
                </div>
              </div>

              {cookiesStatus?.exists && (
                <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-zinc-50/70 dark:bg-zinc-900/40 px-4 py-3 text-xs text-zinc-600 dark:text-zinc-400 space-y-1">
                  <div>生效文件：<span className="font-mono text-zinc-800 dark:text-zinc-200">{cookiesStatus.path}</span></div>
                  {cookiesStatus.auth_cookie_names.length > 0 && (
                    <div>已识别字段：<span className="font-mono text-zinc-800 dark:text-zinc-200">{cookiesStatus.auth_cookie_names.join(', ')}</span></div>
                  )}
                  {cookiesStatus.updated_at && (
                    <div>更新时间：{new Date(cookiesStatus.updated_at).toLocaleString('zh-CN')}（{cookiesStatus.size_bytes} 字节）</div>
                  )}
                </div>
              )}

              {cookiesStatus?.priority_override && (
                <div className="rounded-xl border border-amber-200 bg-amber-50/90 dark:border-amber-500/25 dark:bg-amber-500/10 px-4 py-3 text-xs text-amber-800 dark:text-amber-300">
                  注意：检测到 <span className="font-mono">data/cookies/</span> 下存在更高优先级的 <span className="font-mono">cookies_*.txt</span>，下载时会优先读取该文件，而不是此处保存的 <span className="font-mono">cookies.txt</span>。
                </div>
              )}

              {/* 浏览器 Cookie 回退策略 (#22) */}
              <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div>
                  <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">浏览器 Cookie 自动回退策略</div>
                  <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
                    当未配置 cookies.txt 或验证失败时是否回退读取本机浏览器。当前主机探测结果：
                    <span className="font-mono text-zinc-700 dark:text-zinc-200 ml-1">
                      {cookiesStatus?.detected_browser || '未检测到可用浏览器（无 Chrome 环境不会盲目报错）'}
                    </span>
                  </div>
                </div>
                <select
                  value={cookieFallbackBrowser}
                  disabled={savingKey === 'cookie-fallback'}
                  onChange={(e) => handleSaveCookieFallback(e.target.value)}
                  className="rounded-lg px-3 py-2 text-xs form-input sm:w-48 shrink-0"
                >
                  <option value="auto">自动探测本机浏览器</option>
                  <option value="none">禁用浏览器回退</option>
                  <option value="chrome">强制 Chrome</option>
                  <option value="edge">强制 Edge</option>
                  <option value="firefox">强制 Firefox</option>
                  <option value="chromium">强制 Chromium</option>
                </select>
              </div>

              <div className="space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <label className="text-xs font-medium text-zinc-600 dark:text-zinc-400">
                    粘贴新的 Cookies 内容（写入 <span className="font-mono">{cookiesStatus?.target_path || 'cookies.txt'}</span>）
                  </label>
                  <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-zinc-300 dark:border-zinc-700 px-3 py-1.5 text-xs font-medium text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800 transition-colors">
                    <Upload className="w-3.5 h-3.5" />
                    导入 .txt 文件
                    <input type="file" accept=".txt,text/plain" className="hidden" onChange={handleCookieFileSelect} />
                  </label>
                </div>
                <textarea
                  rows={8}
                  value={cookiesInput}
                  onChange={(e) => setCookiesInput(e.target.value)}
                  className="w-full rounded-xl p-3 text-xs font-mono form-input"
                  placeholder={'# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t...\n\n或直接粘贴单行请求头：\nSID=...; __Secure-1PSID=...; LOGIN_INFO=...'}
                />
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveCookies}
                    disabled={savingKey === 'cookies'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'cookies' ? '保存中...' : '保存 Cookies'}
                  </button>
                </div>
              </div>
            </div>
          )}

          {/* PROXY */}
          {activeTab === 'proxy' && (
            <div className="glass-panel rounded-2xl p-5 space-y-5">
              <div>
                <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Network</div>
                <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">代理设置</h3>
                <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-1">仅作用于 yt-dlp 下载与需要走代理的外部请求，不影响 B 站直连上传。</p>
              </div>

              <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4">
                <div>
                  <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">启用代理</div>
                  <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">下载失败时会自动回退直连重试一次。</div>
                </div>
                <Toggle
                  checked={proxy.useProxy}
                  onChange={(v) => setProxy((s) => ({ ...s, useProxy: v }))}
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">代理地址</label>
                <div className="flex flex-col sm:flex-row gap-2.5">
                  <input
                    type="text"
                    value={proxy.proxyHost}
                    onChange={(e) => setProxy((s) => ({ ...s, proxyHost: e.target.value }))}
                    className="flex-1 rounded-lg px-3 py-2 text-sm font-mono form-input"
                    placeholder="http://127.0.0.1:7890"
                  />
                  <button
                    type="button"
                    onClick={handleTestProxy}
                    disabled={testingProxy}
                    className="inline-flex items-center justify-center gap-1.5 px-4 py-2 rounded-lg border border-zinc-300 dark:border-zinc-700 text-sm font-medium text-zinc-700 dark:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800 transition-colors disabled:opacity-50"
                  >
                    <RefreshCw className={`w-4 h-4 ${testingProxy ? 'animate-spin' : ''}`} />
                    {testingProxy ? '测试中...' : '测试 YouTube 连通性'}
                  </button>
                </div>
              </div>

              {proxyTest && (
                <div
                  className={`rounded-xl border px-4 py-3 text-xs ${
                    proxyTest.reachable
                      ? 'border-emerald-200 bg-emerald-50/90 text-emerald-800 dark:border-emerald-500/25 dark:bg-emerald-500/10 dark:text-emerald-300'
                      : 'border-rose-200 bg-rose-50/90 text-rose-800 dark:border-rose-500/25 dark:bg-rose-500/10 dark:text-rose-300'
                  }`}
                >
                  {proxyTest.reachable
                    ? `连通正常：经 ${proxyTest.proxy_host} 返回 HTTP ${proxyTest.status_code}，耗时 ${proxyTest.latency_ms} ms`
                    : `无法连通（${proxyTest.latency_ms} ms）：${proxyTest.error || `HTTP ${proxyTest.status_code}`}`}
                </div>
              )}

              <div className="flex justify-end">
                <button
                  type="button"
                  onClick={handleSaveProxy}
                  disabled={savingKey === 'proxy'}
                  className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                >
                  <Save className="w-4 h-4" />
                  {savingKey === 'proxy' ? '保存中...' : '保存代理配置'}
                </button>
              </div>
            </div>
          )}

          {/* AI */}
          {activeTab === 'ai' && (
            <div className="space-y-4">
              <div className="rounded-xl border border-indigo-200/80 bg-indigo-50/70 dark:border-indigo-500/20 dark:bg-indigo-500/10 px-4 py-3 text-xs text-indigo-800 dark:text-indigo-300">
                字幕翻译顺序：DeepLX → OpenAI 兼容 → DeepSeek → 免费 Bing → 免费 Google。
                元数据生成顺序：Gemini（开启「用于元数据」）→ OpenAI 兼容 → DeepSeek → 原标题/简介。
              </div>

              {/* DeepSeek */}
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Provider</div>
                    <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">DeepSeek</h3>
                  </div>
                  <Toggle checked={deepseek.enabled} onChange={(v) => setDeepseek((s) => ({ ...s, enabled: v }))} />
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
                      API Key（当前：{deepseek.api_key || '未设置'}）
                    </label>
                    <div className="flex gap-2">
                      <input
                        type="password"
                        value={deepseekKeyDraft}
                        onChange={(e) => {
                          setDeepseekKeyDraft(e.target.value);
                          if (e.target.value) setClearDeepseekKey(false);
                        }}
                        className="flex-1 rounded-lg px-3 py-2 text-sm font-mono form-input"
                        placeholder={clearDeepseekKey ? '保存后将清空 Key' : '留空则保持不变'}
                      />
                      {(deepseek.has_api_key ?? Boolean(deepseek.api_key)) && (
                        <button
                          type="button"
                          onClick={() => {
                            setClearDeepseekKey((v) => !v);
                            setDeepseekKeyDraft('');
                          }}
                          className={`px-3 py-2 rounded-lg text-xs border transition-colors ${
                            clearDeepseekKey
                              ? 'border-rose-400 bg-rose-500/15 text-rose-500'
                              : 'border-zinc-300 dark:border-zinc-700 text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800'
                          }`}
                        >
                          {clearDeepseekKey ? '取消清空' : '清空'}
                        </button>
                      )}
                    </div>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">模型</label>
                    <input
                      type="text"
                      value={deepseek.model}
                      onChange={(e) => setDeepseek((s) => ({ ...s, model: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm font-mono form-input"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">Endpoint</label>
                    <input
                      type="text"
                      value={deepseek.endpoint}
                      onChange={(e) => setDeepseek((s) => ({ ...s, endpoint: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm font-mono form-input"
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-3">
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">超时（秒）</label>
                      <input
                        type="number"
                        value={deepseek.timeout}
                        onChange={(e) => setDeepseek((s) => ({ ...s, timeout: Number(e.target.value) }))}
                        className="w-full rounded-lg px-3 py-2 text-sm form-input"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">Max Tokens</label>
                      <input
                        type="number"
                        value={deepseek.max_tokens}
                        onChange={(e) => setDeepseek((s) => ({ ...s, max_tokens: Number(e.target.value) }))}
                        className="w-full rounded-lg px-3 py-2 text-sm form-input"
                      />
                    </div>
                  </div>
                </div>
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveDeepSeek}
                    disabled={savingKey === 'deepseek'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'deepseek' ? '保存中...' : '保存 DeepSeek'}
                  </button>
                </div>
              </div>

              {/* OpenAI Compatible */}
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Provider</div>
                    <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">OpenAI 兼容接口</h3>
                  </div>
                  <Toggle checked={openai.enabled} onChange={(v) => setOpenai((s) => ({ ...s, enabled: v }))} />
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">Base URL</label>
                    <input
                      type="text"
                      value={openai.base_url}
                      onChange={(e) => setOpenai((s) => ({ ...s, base_url: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm font-mono form-input"
                      placeholder="http://127.0.0.1:11434/v1"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">模型</label>
                    <input
                      type="text"
                      value={openai.model}
                      onChange={(e) => setOpenai((s) => ({ ...s, model: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm font-mono form-input"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
                      API Key（当前：{openai.api_key || '未设置'}）
                    </label>
                    <div className="flex gap-2">
                      <input
                        type="password"
                        value={openaiKeyDraft}
                        onChange={(e) => {
                          setOpenaiKeyDraft(e.target.value);
                          if (e.target.value) setClearOpenaiKey(false);
                        }}
                        className="flex-1 rounded-lg px-3 py-2 text-sm font-mono form-input"
                        placeholder={clearOpenaiKey ? '保存后将清空 Key' : '留空则保持不变'}
                      />
                      {openai.has_api_key && (
                        <button
                          type="button"
                          onClick={() => {
                            setClearOpenaiKey((v) => !v);
                            setOpenaiKeyDraft('');
                          }}
                          className={`px-3 py-2 rounded-lg text-xs border transition-colors ${
                            clearOpenaiKey
                              ? 'border-rose-400 bg-rose-500/15 text-rose-500'
                              : 'border-zinc-300 dark:border-zinc-700 text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800'
                          }`}
                        >
                          {clearOpenaiKey ? '取消清空' : '清空'}
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="grid grid-cols-3 gap-3">
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">温度</label>
                      <input
                        type="number"
                        step="0.1"
                        min={0}
                        max={2}
                        value={openai.temperature}
                        onChange={(e) => setOpenai((s) => ({ ...s, temperature: Number(e.target.value) }))}
                        className="w-full rounded-lg px-3 py-2 text-sm form-input"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">超时(s)</label>
                      <input
                        type="number"
                        value={openai.timeout}
                        onChange={(e) => setOpenai((s) => ({ ...s, timeout: Number(e.target.value) }))}
                        className="w-full rounded-lg px-3 py-2 text-sm form-input"
                      />
                    </div>
                    <div>
                      <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">Tokens</label>
                      <input
                        type="number"
                        value={openai.max_tokens}
                        onChange={(e) => setOpenai((s) => ({ ...s, max_tokens: Number(e.target.value) }))}
                        className="w-full rounded-lg px-3 py-2 text-sm form-input"
                      />
                    </div>
                  </div>
                </div>
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveOpenAI}
                    disabled={savingKey === 'openai'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'openai' ? '保存中...' : '保存 OpenAI 兼容'}
                  </button>
                </div>
              </div>

              {/* DeepLX */}
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Translation</div>
                    <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">DeepLX</h3>
                  </div>
                  <Toggle checked={deeplx.enabled} onChange={(v) => setDeeplx((s) => ({ ...s, enabled: v }))} />
                </div>
                <div className="grid grid-cols-1 md:grid-cols-4 gap-4">
                  <div className="md:col-span-2">
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">完整 /translate 端点</label>
                    <input
                      type="text"
                      value={deeplx.endpoint}
                      onChange={(e) => setDeeplx((s) => ({ ...s, endpoint: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm font-mono form-input"
                      placeholder="http://127.0.0.1:1188/translate"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">源 → 目标</label>
                    <div className="flex gap-2">
                      <input
                        type="text"
                        value={deeplx.source_lang}
                        onChange={(e) => setDeeplx((s) => ({ ...s, source_lang: e.target.value }))}
                        className="w-full rounded-lg px-2 py-2 text-sm font-mono form-input"
                      />
                      <input
                        type="text"
                        value={deeplx.target_lang}
                        onChange={(e) => setDeeplx((s) => ({ ...s, target_lang: e.target.value }))}
                        className="w-full rounded-lg px-2 py-2 text-sm font-mono form-input"
                      />
                    </div>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">超时（秒）</label>
                    <input
                      type="number"
                      value={deeplx.timeout}
                      onChange={(e) => setDeeplx((s) => ({ ...s, timeout: Number(e.target.value) }))}
                      className="w-full rounded-lg px-3 py-2 text-sm form-input"
                    />
                  </div>
                </div>
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveDeepLX}
                    disabled={savingKey === 'deeplx'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'deeplx' ? '保存中...' : '保存 DeepLX'}
                  </button>
                </div>
              </div>

              {/* Gemini */}
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Multimodal</div>
                    <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">Gemini</h3>
                  </div>
                  <Toggle checked={gemini.enabled} onChange={(v) => setGemini((s) => ({ ...s, enabled: v }))} />
                </div>
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
                      API Key（当前：{gemini.api_key || '未设置'}）
                    </label>
                    <div className="flex gap-2">
                      <input
                        type="password"
                        value={geminiKeyDraft}
                        onChange={(e) => {
                          setGeminiKeyDraft(e.target.value);
                          if (e.target.value) setClearGeminiKey(false);
                        }}
                        className="flex-1 rounded-lg px-3 py-2 text-sm font-mono form-input"
                        placeholder={clearGeminiKey ? '保存后将清空 Key' : '留空则保持不变'}
                      />
                      {gemini.has_api_key && (
                        <button
                          type="button"
                          onClick={() => {
                            setClearGeminiKey((v) => !v);
                            setGeminiKeyDraft('');
                          }}
                          className={`px-3 py-2 rounded-lg text-xs border transition-colors ${
                            clearGeminiKey
                              ? 'border-rose-400 bg-rose-500/15 text-rose-500'
                              : 'border-zinc-300 dark:border-zinc-700 text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800'
                          }`}
                        >
                          {clearGeminiKey ? '取消清空' : '清空'}
                        </button>
                      )}
                    </div>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">模型</label>
                    <input
                      type="text"
                      value={gemini.model}
                      onChange={(e) => setGemini((s) => ({ ...s, model: e.target.value }))}
                      className="w-full rounded-lg px-3 py-2 text-sm font-mono form-input"
                    />
                  </div>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div className="flex items-center justify-between rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 px-4 py-3">
                    <span className="text-xs font-medium text-zinc-700 dark:text-zinc-300">用于生成元数据（标题/简介）</span>
                    <Toggle
                      checked={gemini.use_for_metadata}
                      onChange={(v) => setGemini((s) => ({ ...s, use_for_metadata: v }))}
                    />
                  </div>
                  <div className="flex items-center justify-between rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 px-4 py-3">
                    <span className="text-xs font-medium text-zinc-700 dark:text-zinc-300">分析视频画面（多模态）</span>
                    <Toggle
                      checked={gemini.analyze_video}
                      onChange={(v) => setGemini((s) => ({ ...s, analyze_video: v }))}
                    />
                  </div>
                </div>
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveGemini}
                    disabled={savingKey === 'gemini'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'gemini' ? '保存中...' : '保存 Gemini'}
                  </button>
                </div>
              </div>
            </div>
          )}

          {/* BILIBILI */}
          {activeTab === 'bilibili' && (
            <div className="glass-panel rounded-2xl p-5 space-y-5">
              <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2">
                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Defaults</div>
                  <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">B 站投稿默认参数</h3>
                </div>
                <div className="flex items-center gap-2">
                  <span className="rounded-full border border-zinc-200 dark:border-zinc-700 px-2.5 py-0.5 text-[11px] text-zinc-600 dark:text-zinc-400">
                    {categorySource === 'bilibili_api' ? 'B 站实时分区' : '内置常用分区'}
                  </span>
                  <button
                    type="button"
                    onClick={() => loadCategories(true)}
                    disabled={refreshingCategories}
                    className="inline-flex items-center gap-1 rounded-lg border border-zinc-300 dark:border-zinc-700 px-2.5 py-1 text-xs text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800 transition-colors disabled:opacity-50"
                  >
                    <RefreshCw className={`w-3.5 h-3.5 ${refreshingCategories ? 'animate-spin' : ''}`} />
                    同步分区
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div>
                  <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">版权类型</label>
                  <select
                    value={bilibili.copyright}
                    onChange={(e) => setBilibili((s) => ({ ...s, copyright: Number(e.target.value) }))}
                    className="w-full rounded-lg px-3 py-2 text-sm form-input"
                  >
                    <option value={2}>转载（搬运推荐）</option>
                    <option value={1}>自制</option>
                  </select>
                </div>
                <div>
                  <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">动态文案（可选）</label>
                  <input
                    type="text"
                    value={bilibili.dynamic}
                    onChange={(e) => setBilibili((s) => ({ ...s, dynamic: e.target.value }))}
                    placeholder="留空则不附带额外动态文案"
                    className="w-full rounded-lg px-3 py-2 text-sm form-input"
                  />
                </div>
              </div>

              {/* 分区选择器：一级/二级联动 + 快速搜索 */}
              <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/40 p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <label className="text-xs font-semibold text-zinc-700 dark:text-zinc-300">
                    投稿分区（tid）
                  </label>
                  <span className="inline-flex items-center gap-1.5 rounded-full bg-indigo-500/10 px-2.5 py-0.5 text-xs font-medium text-indigo-700 dark:text-indigo-300">
                    {matchedCategory
                      ? `${matchedCategory.parentName} → ${matchedCategory.name} · tid ${matchedCategory.id}`
                      : `当前分区 · tid ${bilibili.tid || '未选择'}`}
                  </span>
                </div>

                <div className="relative">
                  <Search className="w-3.5 h-3.5 text-zinc-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type="text"
                    value={categoryQuery}
                    onChange={(e) => setCategoryQuery(e.target.value)}
                    placeholder="快速搜索分区名或 tid（例如：数码、日常、野生技能、122）"
                    className="w-full rounded-lg pl-8 pr-3 py-1.5 text-xs form-input"
                  />
                </div>

                {filteredCategoryMatches.length > 0 && (
                  <div className="flex flex-wrap gap-1.5">
                    {filteredCategoryMatches.map((item) => (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => {
                          setSelectedParentId(item.parentId);
                          setBilibili((s) => ({ ...s, tid: item.id }));
                          setCategoryQuery('');
                        }}
                        className={`rounded-lg px-2.5 py-1 text-xs border transition-colors ${
                          bilibili.tid === item.id
                            ? 'border-indigo-500 bg-indigo-500/15 text-indigo-700 dark:text-indigo-300'
                            : 'border-zinc-200 dark:border-zinc-700 bg-white/80 dark:bg-zinc-800/70 text-zinc-700 dark:text-zinc-300 hover:border-indigo-400'
                        }`}
                      >
                        {item.parentName} → {item.name} ({item.id})
                      </button>
                    ))}
                  </div>
                )}

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-[11px] font-medium text-zinc-500 dark:text-zinc-400 mb-1">一级分区</label>
                    <select
                      value={activeParent?.id ?? ''}
                      onChange={(e) => {
                        const parentId = Number(e.target.value);
                        setSelectedParentId(parentId);
                        const nextParent = categories.find((c) => c.id === parentId);
                        const firstChild = nextParent?.children?.[0];
                        if (firstChild) {
                          setBilibili((s) => ({ ...s, tid: firstChild.id }));
                        } else if (nextParent) {
                          setBilibili((s) => ({ ...s, tid: nextParent.id }));
                        }
                      }}
                      className="w-full rounded-lg px-3 py-2 text-sm form-input"
                    >
                      {categories.map((parent) => (
                        <option key={parent.id} value={parent.id}>
                          {parent.name} ({parent.id})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block text-[11px] font-medium text-zinc-500 dark:text-zinc-400 mb-1">二级分区（tid）</label>
                    <select
                      value={bilibili.tid}
                      onChange={(e) => setBilibili((s) => ({ ...s, tid: Number(e.target.value) }))}
                      className="w-full rounded-lg px-3 py-2 text-sm form-input"
                    >
                      {!matchedCategory && bilibili.tid > 0 && (
                        <option value={bilibili.tid}>当前自定义分区 ({bilibili.tid})</option>
                      )}
                      {(activeParent?.children && activeParent.children.length > 0
                        ? activeParent.children
                        : activeParent
                          ? [activeParent]
                          : []
                      ).map((child) => (
                        <option key={child.id} value={child.id}>
                          {child.name} ({child.id})
                        </option>
                      ))}
                    </select>
                  </div>
                </div>
              </div>

              {bilibili.copyright === 2 && (
                <div>
                  <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">转载来源（可选）</label>
                  <input
                    type="text"
                    value={bilibili.source}
                    onChange={(e) => setBilibili((s) => ({ ...s, source: e.target.value }))}
                    className="w-full rounded-lg px-3 py-2 text-sm form-input"
                    placeholder="留空时自动填充原视频链接（推荐）"
                  />
                  <p className="mt-1 text-[11px] text-zinc-500 dark:text-zinc-400">
                    留空会自动使用原视频 URL（如 https://www.youtube.com/watch?v=...）；仅需统一固定来源时填写。
                  </p>
                </div>
              )}

              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div>
                  <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">自定义标题模板（可选）</label>
                  <input
                    type="text"
                    value={bilibili.custom_title_template}
                    onChange={(e) => setBilibili((s) => ({ ...s, custom_title_template: e.target.value }))}
                    className="w-full rounded-lg px-3 py-2 text-sm form-input"
                    placeholder="{ai_title} | {original_title}"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">自定义简介模板（可选）</label>
                  <input
                    type="text"
                    value={bilibili.custom_desc_template}
                    onChange={(e) => setBilibili((s) => ({ ...s, custom_desc_template: e.target.value }))}
                    className="w-full rounded-lg px-3 py-2 text-sm form-input"
                    placeholder="{ai_desc}"
                  />
                </div>
              </div>

              {/* 生效开关 */}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="flex items-center justify-between rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 px-4 py-3">
                  <div>
                    <div className="text-xs font-medium text-zinc-700 dark:text-zinc-300">禁止转载</div>
                    {bilibili.copyright === 2 && (
                      <div className="text-[11px] text-zinc-500 dark:text-zinc-400">仅自制模式生效</div>
                    )}
                  </div>
                  <Toggle
                    checked={bilibili.no_reprint === 1}
                    disabled={bilibili.copyright === 2}
                    onChange={(v) => setBilibili((s) => ({ ...s, no_reprint: v ? 1 : 0 }))}
                  />
                </div>
                <div className="flex items-center justify-between rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 px-4 py-3">
                  <span className="text-xs font-medium text-zinc-700 dark:text-zinc-300">开启充电面板</span>
                  <Toggle
                    checked={bilibili.open_elec === 1}
                    onChange={(v) => setBilibili((s) => ({ ...s, open_elec: v ? 1 : 0 }))}
                  />
                </div>
              </div>

              {/* 字幕自动上传延迟 (#19) */}
              <div className="max-w-md">
                <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
                  字幕自动上传延迟（分钟）
                </label>
                <input
                  type="number"
                  min={0}
                  value={bilibili.subtitle_upload_delay_minutes ?? 60}
                  onChange={(e) =>
                    setBilibili((s) => ({
                      ...s,
                      subtitle_upload_delay_minutes: Math.max(0, Number(e.target.value) || 0),
                    }))
                  }
                  className="w-full max-w-xs rounded-lg px-3 py-2 text-sm font-mono form-input"
                />
                <p className="mt-1 text-[11px] text-zinc-500 dark:text-zinc-400">
                  默认 60 分钟（等待 B 站转码完成）；设为 0 表示视频上传完成后由调度器尽快自动上传字幕。
                </p>
              </div>

              {/* 预留高级开关（SDK 暂未生效） */}
              <details className="rounded-xl border border-zinc-200/70 dark:border-zinc-800/80 bg-zinc-50/70 dark:bg-zinc-900/30 px-4 py-3">
                <summary className="cursor-pointer text-xs font-medium text-zinc-500 dark:text-zinc-400 select-none">
                  预留高级开关（当前 B 站 SDK 暂未生效，仅写入配置）
                </summary>
                <div className="mt-3 grid grid-cols-1 sm:grid-cols-3 gap-3">
                  {[
                    { label: '展示精选评论', checked: bilibili.up_selection_reply === 1, onChange: (v: boolean) => setBilibili((s) => ({ ...s, up_selection_reply: v ? 1 : 0 })) },
                    { label: '关闭评论区', checked: bilibili.up_close_reply === 1, onChange: (v: boolean) => setBilibili((s) => ({ ...s, up_close_reply: v ? 1 : 0 })) },
                    { label: '关闭打赏', checked: bilibili.up_close_reward === 1, onChange: (v: boolean) => setBilibili((s) => ({ ...s, up_close_reward: v ? 1 : 0 })) },
                  ].map((item) => (
                    <div
                      key={item.label}
                      className="flex items-center justify-between rounded-xl border border-zinc-200/70 dark:border-zinc-800 bg-white/50 dark:bg-zinc-900/40 px-3.5 py-2.5"
                    >
                      <span className="text-xs text-zinc-600 dark:text-zinc-400">{item.label}</span>
                      <Toggle checked={item.checked} onChange={item.onChange} />
                    </div>
                  ))}
                </div>
              </details>

              <div className="flex justify-end">
                <button
                  type="button"
                  onClick={handleSaveBilibili}
                  disabled={savingKey === 'bilibili'}
                  className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                >
                  <Save className="w-4 h-4" />
                  {savingKey === 'bilibili' ? '保存中...' : '保存投稿默认配置'}
                </button>
              </div>
            </div>
          )}

          {/* STORAGE (#21) */}
          {activeTab === 'storage' && (
            <div className="space-y-4">
              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div>
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Disk Usage</div>
                    <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">磁盘占用与手动清理</h3>
                    {storageUsage?.root_dir && (
                      <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5 font-mono">{storageUsage.root_dir}</p>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      onClick={() => handleCleanupStorage('temp')}
                      disabled={savingKey !== null || !storageUsage?.reclaimable_temp_bytes}
                      className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-medium disabled:opacity-50"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      <span>一键清理临时音频/切片 ({formatBytes(storageUsage?.reclaimable_temp_bytes || 0)})</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => handleCleanupStorage('uploaded_videos')}
                      disabled={savingKey !== null || !storageUsage?.reclaimable_video_bytes}
                      className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg border border-rose-300 dark:border-rose-500/40 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-500/10 text-xs font-medium disabled:opacity-50"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      <span>清理已上传视频 ({formatBytes(storageUsage?.reclaimable_video_bytes || 0)})</span>
                    </button>
                  </div>
                </div>

                <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
                  <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">总占用</div>
                    <div className="mt-1 text-base font-semibold text-zinc-900 dark:text-zinc-100">
                      {formatBytes(storageUsage?.total_bytes || 0)}
                    </div>
                  </div>
                  <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">视频文件</div>
                    <div className="mt-1 text-base font-semibold text-zinc-900 dark:text-zinc-100">
                      {formatBytes(storageUsage?.video_bytes || 0)}
                    </div>
                  </div>
                  <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">临时音频/切片</div>
                    <div className="mt-1 text-base font-semibold text-amber-600 dark:text-amber-400">
                      {formatBytes(storageUsage?.temp_bytes || 0)}
                    </div>
                  </div>
                  <div className="rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-3.5">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">任务目录数</div>
                    <div className="mt-1 text-base font-semibold text-zinc-900 dark:text-zinc-100">
                      {storageUsage?.video_count || 0}
                    </div>
                  </div>
                </div>

                {storageUsage && storageUsage.items.length > 0 && (
                  <div className="overflow-x-auto rounded-xl border border-zinc-200/80 dark:border-zinc-800">
                    <table className="w-full text-left text-xs">
                      <thead className="bg-zinc-50 dark:bg-zinc-900/60 text-zinc-500 dark:text-zinc-400">
                        <tr>
                          <th className="px-3 py-2 font-medium">视频</th>
                          <th className="px-3 py-2 font-medium">状态</th>
                          <th className="px-3 py-2 font-medium">视频文件</th>
                          <th className="px-3 py-2 font-medium">临时产物</th>
                          <th className="px-3 py-2 font-medium text-right">操作</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-zinc-200/70 dark:divide-zinc-800">
                        {storageUsage.items.slice(0, 20).map((item) => (
                          <tr key={item.dir} className="bg-white/40 dark:bg-zinc-950/20">
                            <td className="px-3 py-2 max-w-[220px] truncate text-zinc-800 dark:text-zinc-200" title={item.title || item.video_id}>
                              {item.title || item.video_id}
                            </td>
                            <td className="px-3 py-2 font-mono text-zinc-500">{item.status || '-'}</td>
                            <td className="px-3 py-2 font-mono text-zinc-700 dark:text-zinc-300">{formatBytes(item.video_bytes)}</td>
                            <td className="px-3 py-2 font-mono text-amber-600 dark:text-amber-400">{formatBytes(item.temp_bytes)}</td>
                            <td className="px-3 py-2 text-right space-x-1.5 whitespace-nowrap">
                              {item.can_clean_temp && (
                                <button
                                  type="button"
                                  onClick={() => handleCleanupStorage('temp', item.video_id)}
                                  disabled={savingKey !== null}
                                  className="px-2 py-1 rounded bg-indigo-50 dark:bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 hover:bg-indigo-100 disabled:opacity-50"
                                >
                                  清临时
                                </button>
                              )}
                              {item.can_clean_video && (
                                <button
                                  type="button"
                                  onClick={() => handleCleanupStorage('uploaded_videos', item.video_id)}
                                  disabled={savingKey !== null}
                                  className="px-2 py-1 rounded bg-rose-50 dark:bg-rose-500/15 text-rose-700 dark:text-rose-300 hover:bg-rose-100 disabled:opacity-50"
                                >
                                  清视频
                                </button>
                              )}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </div>

              <div className="glass-panel rounded-2xl p-5 space-y-4">
                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Auto Cleanup Policy</div>
                  <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">自动清理策略</h3>
                </div>

                <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4">
                  <div>
                    <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">准备完成后自动清理临时音频与切片</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
                      任务进入就绪态（200）后自动清理 bcut_segments/ 与临时 mp3/wav 文件，保留原始视频、正式字幕与封面（默认开启）。
                    </div>
                  </div>
                  <Toggle
                    checked={storagePolicy.auto_clean_temp_audio}
                    onChange={(v) => setStoragePolicy((s) => ({ ...s, auto_clean_temp_audio: v }))}
                  />
                </div>

                <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4">
                  <div>
                    <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">全部上传完成后自动清理本地原始视频（mp4）</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
                      任务完成（400，含跳过字幕直接完成）后自动删除大体积视频文件，保留字幕与元数据记录（默认关闭）。
                    </div>
                  </div>
                  <Toggle
                    checked={storagePolicy.auto_clean_uploaded_video}
                    onChange={(v) => setStoragePolicy((s) => ({ ...s, auto_clean_uploaded_video: v }))}
                  />
                </div>

                <div className="max-w-md">
                  <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
                    已完成任务视频保留天数（0 表示不按天数自动删除）
                  </label>
                  <input
                    type="number"
                    min={0}
                    value={storagePolicy.retention_days}
                    onChange={(e) =>
                      setStoragePolicy((s) => ({
                        ...s,
                        retention_days: Math.max(0, Number(e.target.value) || 0),
                      }))
                    }
                    className="w-full max-w-xs rounded-lg px-3 py-2 text-sm font-mono form-input"
                  />
                </div>

                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveStoragePolicy}
                    disabled={savingKey === 'storage-policy'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'storage-policy' ? '保存中...' : '保存存储清理策略'}
                  </button>
                </div>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}
