"use client";

import { ChangeEvent, useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertCircle,
  CheckCircle2,
  Cookie,
  Globe,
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

type SettingsTab = 'general' | 'cookies' | 'proxy' | 'ai' | 'bilibili';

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
  language: string;
  model_path: string;
  threads: number;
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
  { id: 'general', label: '基础与上传', icon: Settings },
  { id: 'cookies', label: 'YouTube Cookies', icon: Cookie },
  { id: 'proxy', label: '代理设置', icon: Globe },
  { id: 'ai', label: '翻译与 AI', icon: Sparkles },
  { id: 'bilibili', label: 'B 站投稿默认', icon: Tv },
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
    language: 'en',
    model_path: '',
    threads: 0,
  });

  const [cookiesStatus, setCookiesStatus] = useState<CookiesStatus | null>(null);
  const [cookiesInput, setCookiesInput] = useState('');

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
      ]);

      const [autoEnv, whisperEnv, cookiesEnv, proxyEnv, dsEnv, oaiEnv, dlxEnv, gemEnv, biliEnv, catEnv] =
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
        ]);

      const failed: string[] = [];
      if (autoEnv.code === 200 && autoEnv.data) setAutoUpload(Boolean(autoEnv.data.enabled));
      else failed.push('自动上传');
      if (whisperEnv.code === 200 && whisperEnv.data) setWhisper(whisperEnv.data);
      else failed.push('字幕配置');
      if (cookiesEnv.code === 200 && cookiesEnv.data) setCookiesStatus(cookiesEnv.data);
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
      const res = await apiFetch('/config/whisper', {
        method: 'PUT',
        body: JSON.stringify({
          enabled: whisper.enabled,
          language: whisper.language,
        }),
      });
      const env = await readEnvelope<WhisperConfig>(res);
      if (!res.ok || env.code !== 200 || !env.data) {
        showNotice('error', env.message || '保存字幕配置失败');
        return;
      }
      setWhisper(env.data);
      showNotice('success', env.message || '字幕分支配置已保存');
    } catch {
      showNotice('error', '保存失败，请检查后端服务');
    } finally {
      setSavingKey(null);
    }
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
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-500">Subtitles</div>
                  <h3 className="text-base font-semibold text-zinc-900 dark:text-zinc-100 mt-0.5">字幕识别分支</h3>
                </div>
                <div className="flex items-center justify-between gap-4 rounded-xl border border-zinc-200/80 dark:border-zinc-800 bg-white/60 dark:bg-zinc-900/50 p-4">
                  <div>
                    <div className="text-sm font-medium text-zinc-900 dark:text-zinc-100">启用 B 站必剪字幕分支（原 WhisperConfig）</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
                      开启时优先拉取 YouTube 原生字幕，缺失时复用本地字幕或调用 B 站必剪 ASR；关闭时仅依赖数据库已有字幕 JSON。
                    </div>
                  </div>
                  <Toggle
                    checked={whisper.enabled}
                    onChange={(v) => setWhisper((s) => ({ ...s, enabled: v }))}
                  />
                </div>
                <div className="max-w-lg">
                  <label className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">默认语言</label>
                  <input
                    type="text"
                    value={whisper.language}
                    onChange={(e) => setWhisper((s) => ({ ...s, language: e.target.value }))}
                    className="w-full max-w-sm rounded-lg px-3 py-2 text-sm form-input"
                    placeholder="en"
                  />
                  <p className="mt-1.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                    填 auto 或留空可自动探测视频原声字幕；填 en 等语种未命中时也会自动回退探测视频实际可用字幕（如韩/日/中原生字幕）。回退的 B 站必剪 ASR 仅支持中文语音识别，外语视频缺失 YouTube 字幕时会自动拦截疑似中文空耳结果。
                  </p>
                </div>
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleSaveWhisper}
                    disabled={savingKey === 'whisper'}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition-colors disabled:opacity-50"
                  >
                    <Save className="w-4 h-4" />
                    {savingKey === 'whisper' ? '保存中...' : '保存字幕配置'}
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
        </>
      )}
    </div>
  );
}
