"use client";

import { useState, useEffect, useCallback } from 'react';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { User, LogOut, Settings, ListChecks, Clock, Link2, Moon, Sun, Menu, X } from 'lucide-react';
import { useTheme } from '@/contexts/ThemeContext';

interface UserInfo {
  id: string;
  name: string;
  mid: string;
  avatar?: string;
}

interface AppLayoutProps {
  children: React.ReactNode;
}

interface AppLayoutWithAuthProps extends AppLayoutProps {
  user: UserInfo;
  onLogout: () => void;
}

export default function AppLayout({ children, user, onLogout }: AppLayoutWithAuthProps) {
  const pathname = usePathname();
  const { theme, toggleTheme } = useTheme();
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);

  // 移动端菜单打开时禁止背景滚动
  useEffect(() => {
    if (mobileMenuOpen) {
      document.body.style.overflow = 'hidden';
    } else {
      document.body.style.overflow = '';
    }
    return () => {
      document.body.style.overflow = '';
    };
  }, [mobileMenuOpen]);

  // 路由切换时自动关闭移动端菜单
  useEffect(() => {
    setMobileMenuOpen(false);
  }, [pathname]);

  // 已登录状态 - 显示完整的应用布局
  return (
    <div className="relative min-h-screen bg-zinc-100 dark:bg-zinc-950 text-zinc-900 dark:text-zinc-100 bg-grid transition-colors duration-200">
      <div className="pointer-events-none fixed inset-0 overflow-hidden">
        <div className="absolute left-[-12rem] top-[-10rem] h-[28rem] w-[28rem] rounded-full bg-indigo-200/35 blur-3xl dark:bg-indigo-500/[0.07]" />
        <div className="absolute bottom-[-14rem] right-[-10rem] h-[30rem] w-[30rem] rounded-full bg-cyan-100/45 blur-3xl dark:bg-cyan-500/[0.06]" />
      </div>

      {/* 顶部导航 */}
      <header className="sticky top-0 z-50 bg-white/80 dark:bg-zinc-900/80 backdrop-blur-md border-b border-zinc-200/80 dark:border-zinc-800/80">
        <div className="container mx-auto px-4">
          <div className="flex items-center justify-between h-16">
            <div className="flex items-center space-x-4">
              {/* 移动端汉堡菜单按钮 */}
              <button
                onClick={() => setMobileMenuOpen(!mobileMenuOpen)}
                className="lg:hidden p-2 rounded-lg text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800 hover:text-zinc-900 dark:hover:text-white transition-colors"
              >
                {mobileMenuOpen ? <X className="w-6 h-6" /> : <Menu className="w-6 h-6" />}
              </button>

              <Link href="/" className="text-xl font-bold tracking-tight text-zinc-900 dark:text-white">
                YTB2BILI <span className="font-normal text-zinc-500 dark:text-zinc-400">Console</span>
              </Link>
            </div>

            <div className="flex items-center space-x-2 md:space-x-3">
              <div className="hidden md:flex items-center space-x-2 text-sm text-zinc-600 dark:text-zinc-400 px-2.5 py-1 rounded-lg bg-zinc-100/80 dark:bg-zinc-800/70 border border-zinc-200/70 dark:border-zinc-700/60">
                <User className="w-4 h-4" />
                <span>{user.name}</span>
              </div>

              <button
                onClick={toggleTheme}
                className="flex items-center justify-center p-2 rounded-lg text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800 hover:text-zinc-900 dark:hover:text-white transition-colors"
                title={theme === 'light' ? '切换到深色模式' : '切换到浅色模式'}
              >
                {theme === 'light' ? <Moon className="w-4 h-4" /> : <Sun className="w-4 h-4" />}
              </button>

              <button
                onClick={onLogout}
                className="flex items-center space-x-1.5 px-2.5 md:px-3 py-1.5 rounded-lg text-sm font-medium text-zinc-600 dark:text-zinc-300 hover:bg-rose-50 dark:hover:bg-rose-500/15 hover:text-rose-600 dark:hover:text-rose-400 transition-colors"
              >
                <LogOut className="w-4 h-4" />
                <span className="hidden md:inline">退出登录</span>
              </button>
            </div>
          </div>
        </div>
      </header>

      <div className="relative container mx-auto px-4 py-4 md:py-8">
        <div className="flex gap-4 md:gap-8">
          {/* 侧边栏 - 桌面端固定显示，移动端折叠 */}
          <div className={`
            fixed lg:static inset-0 z-40 lg:z-auto
            ${mobileMenuOpen ? 'block' : 'hidden lg:block'}
            lg:w-64 lg:flex-shrink-0
          `}>
            {/* 移动端遮罩层 */}
            {mobileMenuOpen && (
              <div
                className="lg:hidden fixed inset-0 bg-black/50"
                onClick={() => setMobileMenuOpen(false)}
              />
            )}

            {/* 导航菜单 */}
            <nav className={`
              lg:relative fixed left-0 top-0 bottom-0
              w-64 lg:w-full
              glass-panel lg:rounded-2xl p-4
              overflow-y-auto
              transform transition-transform lg:transform-none
              ${mobileMenuOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0'}
            `}>
              {/* 移动端关闭按钮 */}
              <div className="lg:hidden flex justify-between items-center mb-4 pb-4 border-b border-zinc-200 dark:border-zinc-800">
                <span className="text-lg font-semibold text-zinc-900 dark:text-white">菜单</span>
                <button
                  onClick={() => setMobileMenuOpen(false)}
                  className="p-2 text-zinc-600 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-white"
                >
                  <X className="w-5 h-5" />
                </button>
              </div>

              <ul className="space-y-1.5"
                onClick={() => setMobileMenuOpen(false)} /* 点击导航项后关闭菜单 */
              >
                <li>
                  <Link
                    href="/"
                    className={`w-full flex items-center space-x-3 px-3 py-2.5 rounded-xl text-sm font-medium text-left transition-colors ${
                      pathname === '/'
                        ? 'bg-zinc-900 text-white dark:bg-white/[0.1] dark:text-white shadow-sm'
                        : 'text-zinc-700 dark:text-zinc-300 hover:bg-zinc-200/60 dark:hover:bg-white/[0.05]'
                    }`}
                  >
                    <User className="w-4 h-4" />
                    <span>主页</span>
                  </Link>
                </li>

                <li>
                  <Link
                    href="/dashboard"
                    className={`w-full flex items-center space-x-3 px-3 py-2.5 rounded-xl text-sm font-medium text-left transition-colors ${
                      pathname === '/dashboard'
                        ? 'bg-zinc-900 text-white dark:bg-white/[0.1] dark:text-white shadow-sm'
                        : 'text-zinc-700 dark:text-zinc-300 hover:bg-zinc-200/60 dark:hover:bg-white/[0.05]'
                    }`}
                  >
                    <ListChecks className="w-4 h-4" />
                    <span>任务队列</span>
                  </Link>
                </li>

                <li>
                  <Link
                    href="/schedule"
                    className={`w-full flex items-center space-x-3 px-3 py-2.5 rounded-xl text-sm font-medium text-left transition-colors ${
                      pathname === '/schedule'
                        ? 'bg-zinc-900 text-white dark:bg-white/[0.1] dark:text-white shadow-sm'
                        : 'text-zinc-700 dark:text-zinc-300 hover:bg-zinc-200/60 dark:hover:bg-white/[0.05]'
                    }`}
                  >
                    <Clock className="w-4 h-4" />
                    <span>定时上传</span>
                  </Link>
                </li>

                <li>
                  <Link
                    href="/accounts"
                    className={`w-full flex items-center space-x-3 px-3 py-2.5 rounded-xl text-sm font-medium text-left transition-colors ${
                      pathname === '/accounts'
                        ? 'bg-zinc-900 text-white dark:bg-white/[0.1] dark:text-white shadow-sm'
                        : 'text-zinc-700 dark:text-zinc-300 hover:bg-zinc-200/60 dark:hover:bg-white/[0.05]'
                    }`}
                  >
                    <Link2 className="w-4 h-4" />
                    <span>账号绑定</span>
                  </Link>
                </li>

                <li>
                  <Link
                    href="/settings"
                    className={`w-full flex items-center space-x-3 px-3 py-2.5 rounded-xl text-sm font-medium text-left transition-colors ${
                      pathname === '/settings'
                        ? 'bg-zinc-900 text-white dark:bg-white/[0.1] dark:text-white shadow-sm'
                        : 'text-zinc-700 dark:text-zinc-300 hover:bg-zinc-200/60 dark:hover:bg-white/[0.05]'
                    }`}
                  >
                    <Settings className="w-4 h-4" />
                    <span>系统设置</span>
                  </Link>
                </li>
              </ul>
            </nav>
          </div>

          {/* 主内容区 */}
          <div className="flex-1">
            {children}
          </div>
        </div>
      </div>
    </div>
  );
}
