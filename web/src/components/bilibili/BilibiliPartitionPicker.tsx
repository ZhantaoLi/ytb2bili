'use client';

import { useState, useEffect, useMemo, useCallback } from 'react';
import { RefreshCw, Search } from 'lucide-react';
import { apiFetch } from '@/lib/api';

export interface BilibiliSubCategory {
  id: number;
  name: string;
  desc?: string;
}

export interface BilibiliCategoryGroup {
  id: number;
  name: string;
  children?: BilibiliSubCategory[];
}

interface CategoryListResponse {
  typelist?: BilibiliCategoryGroup[];
  categories?: BilibiliCategoryGroup[];
  source?: string;
}

interface BilibiliPartitionPickerProps {
  value: number;
  onChange: (tid: number) => void;
  compact?: boolean;
}

export default function BilibiliPartitionPicker({
  value,
  onChange,
  compact = false,
}: BilibiliPartitionPickerProps) {
  const [groups, setGroups] = useState<BilibiliCategoryGroup[]>([]);
  const [source, setSource] = useState('');
  const [loading, setLoading] = useState(false);
  const [search, setSearch] = useState('');
  const [selectedParentId, setSelectedParentId] = useState<number>(0);

  const loadCategories = useCallback(async (refresh = false) => {
    setLoading(true);
    try {
      const res = await apiFetch(`/category/list${refresh ? '?refresh=1' : ''}`);
      const json = await res.json();
      const data: CategoryListResponse | undefined = json?.data;
      const list = Array.isArray(data?.typelist)
        ? data.typelist
        : Array.isArray(data?.categories)
          ? data.categories
          : null;
      if ((json?.code === 200 || json?.code === 0) && list) {
        setGroups(list);
        setSource(data?.source || '');
      }
    } catch (err) {
      console.error('加载 B 站分区列表失败:', err);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadCategories(false);
  }, [loadCategories]);

  const flatItems = useMemo(() => {
    const out: Array<{ id: number; name: string; parentId: number; parentName: string }> = [];
    for (const group of groups) {
      if (Array.isArray(group.children) && group.children.length > 0) {
        for (const child of group.children) {
          out.push({
            id: child.id,
            name: child.name,
            parentId: group.id,
            parentName: group.name,
          });
        }
      } else {
        out.push({
          id: group.id,
          name: group.name,
          parentId: group.id,
          parentName: group.name,
        });
      }
    }
    return out;
  }, [groups]);

  const currentItem = useMemo(
    () => flatItems.find((item) => item.id === value) || null,
    [flatItems, value]
  );

  useEffect(() => {
    if (currentItem) {
      setSelectedParentId(currentItem.parentId);
    } else if (groups.length > 0 && selectedParentId === 0) {
      setSelectedParentId(groups[0].id);
    }
  }, [currentItem, groups, selectedParentId]);

  const filteredMatches = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return [];
    return flatItems
      .filter(
        (item) =>
          item.name.toLowerCase().includes(q) ||
          item.parentName.toLowerCase().includes(q) ||
          String(item.id).includes(q)
      )
      .slice(0, 12);
  }, [flatItems, search]);

  const activeGroup = useMemo(
    () => groups.find((g) => g.id === selectedParentId) || groups[0] || null,
    [groups, selectedParentId]
  );

  const subOptions = useMemo(() => {
    if (!activeGroup) return [];
    if (Array.isArray(activeGroup.children) && activeGroup.children.length > 0) {
      return activeGroup.children;
    }
    return [{ id: activeGroup.id, name: activeGroup.name }];
  }, [activeGroup]);

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-xs text-zinc-500 dark:text-zinc-400">
          当前分区：
          <span className="font-medium text-zinc-900 dark:text-zinc-100">
            {currentItem ? `${currentItem.parentName} → ${currentItem.name}` : '自定义分区'}
          </span>{' '}
          <span className="font-mono text-indigo-600 dark:text-indigo-400">(tid={value})</span>
          {source && <span className="ml-1.5 text-[11px] opacity-75">[{source}]</span>}
        </div>
        <button
          type="button"
          onClick={() => loadCategories(true)}
          disabled={loading}
          className="inline-flex items-center gap-1 rounded-md border border-zinc-200 dark:border-zinc-700 px-2 py-1 text-xs text-zinc-600 dark:text-zinc-300 hover:bg-zinc-50 dark:hover:bg-zinc-800 disabled:opacity-50"
        >
          <RefreshCw className={`w-3 h-3 ${loading ? 'animate-spin' : ''}`} />
          <span>刷新分区</span>
        </button>
      </div>

      {/* 快速搜索 */}
      <div className="relative">
        <Search className="w-3.5 h-3.5 text-zinc-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          type="text"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="搜索分区名称或 tid（如 野生技能、日常、科技、122）..."
          className={`w-full pl-8 pr-3 ${compact ? 'py-1.5 text-xs' : 'py-2 text-sm'} rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 focus:outline-none focus:ring-2 focus:ring-indigo-500/40`}
        />
      </div>

      {filteredMatches.length > 0 && (
        <div className="flex flex-wrap gap-1.5 p-2 rounded-lg bg-zinc-50 dark:bg-zinc-800/60 border border-zinc-200/80 dark:border-zinc-700/80">
          {filteredMatches.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => {
                onChange(item.id);
                setSelectedParentId(item.parentId);
                setSearch('');
              }}
              className={`px-2 py-1 rounded text-xs transition-colors ${
                item.id === value
                  ? 'bg-indigo-600 text-white'
                  : 'bg-white dark:bg-zinc-900 text-zinc-700 dark:text-zinc-200 border border-zinc-200 dark:border-zinc-700 hover:border-indigo-400'
              }`}
            >
              {item.parentName} / {item.name} ({item.id})
            </button>
          ))}
        </div>
      )}

      {/* 一级 / 二级级联下拉 + 直接 tid 输入 */}
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
        <select
          value={selectedParentId}
          onChange={(e) => {
            const pid = Number(e.target.value);
            setSelectedParentId(pid);
            const grp = groups.find((g) => g.id === pid);
            if (grp) {
              const firstId = grp.children && grp.children.length > 0 ? grp.children[0].id : grp.id;
              onChange(firstId);
            }
          }}
          className={`rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 px-2.5 ${compact ? 'py-1.5 text-xs' : 'py-2 text-sm'}`}
        >
          {groups.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name}
            </option>
          ))}
        </select>

        <select
          value={value}
          onChange={(e) => onChange(Number(e.target.value))}
          className={`rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 px-2.5 ${compact ? 'py-1.5 text-xs' : 'py-2 text-sm'}`}
        >
          {subOptions.map((sub) => (
            <option key={sub.id} value={sub.id}>
              {sub.name} ({sub.id})
            </option>
          ))}
          {!subOptions.some((s) => s.id === value) && (
            <option value={value}>自定义 ({value})</option>
          )}
        </select>

        <input
          type="number"
          min={1}
          value={value || ''}
          onChange={(e) => {
            const n = Number(e.target.value);
            if (!Number.isNaN(n) && n >= 0) onChange(n);
          }}
          placeholder="tid"
          className={`rounded-lg border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 px-2.5 font-mono ${compact ? 'py-1.5 text-xs' : 'py-2 text-sm'}`}
        />
      </div>
    </div>
  );
}
