"use client";

import { useState } from 'react';
import TaskQueueStats from '@/components/dashboard/TaskQueueStats';
import { ListChecks } from 'lucide-react';

export default function DashboardPage() {
  // const { user, loading, handleLoginSuccess, handleRefreshStatus, handleLogout } = useAuth();
  const [selectedVideoId, setSelectedVideoId] = useState<string | null>(null);

  const handleVideoSelect = (videoId: string) => {
    setSelectedVideoId(videoId);
  };

  return (
      <div className="glass-panel rounded-2xl">
        <div className="relative p-6 border-b border-zinc-200/70 dark:border-zinc-800/80">
          <div className="flex items-center space-x-3">
            <ListChecks className="w-5 h-5 text-zinc-600 dark:text-zinc-400" />
            <h2 className="text-lg font-semibold text-zinc-900 dark:text-zinc-100">任务队列</h2>
          </div>
        </div>
        
        <div className="p-6">
          <TaskQueueStats onVideoSelect={handleVideoSelect} />
        </div>
      </div>
  );
}