'use client';

import { useState } from 'react';
import { Upload, FileText, AlertCircle, CheckCircle, Loader2, Trash2, SlidersHorizontal } from 'lucide-react';
import { apiFetch } from '@/lib/api';
import UploadConfigModal from './UploadConfigModal';

interface VideoActionsProps {
  videoId: string;
  status: string;
  onSuccess?: () => void;
}

export default function VideoActions({ videoId, status, onSuccess }: VideoActionsProps) {
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  const [uploadModalOpen, setUploadModalOpen] = useState(false);

  const handleManualUploadVideo = async () => {
    if (!confirm('确定要立即上传视频吗？这将打断定时上传队列。')) {
      return;
    }

    setUploading(true);
    setError(null);
    setSuccess(null);

    try {
      const response = await apiFetch(`/videos/${videoId}/upload/video`, {
        method: 'POST',
      });

      const data = await response.json();

      if (data.code === 200) {
        setSuccess('视频上传任务已启动，请等待上传完成');
        setTimeout(() => {
          onSuccess?.();
        }, 2000);
      } else {
        setError(data.message || '上传视频失败');
      }
    } catch (err: any) {
      console.error('上传视频失败:', err);
      setError('网络错误，请重试');
    } finally {
      setUploading(false);
    }
  };

  const handleManualUploadSubtitle = async () => {
    if (!confirm('确定要立即上传字幕吗？')) {
      return;
    }

    setUploading(true);
    setError(null);
    setSuccess(null);

    try {
      const response = await apiFetch(`/videos/${videoId}/upload/subtitle`, {
        method: 'POST',
      });

      const data = await response.json();

      if (data.code === 200) {
        setSuccess('字幕上传任务已启动，请等待上传完成');
        setTimeout(() => {
          onSuccess?.();
        }, 2000);
      } else {
        setError(data.message || '上传字幕失败');
      }
    } catch (err: any) {
      console.error('上传字幕失败:', err);
      setError('网络错误，请重试');
    } finally {
      setUploading(false);
    }
  };

  const handleDeleteVideo = async () => {
    if (!confirm('⚠️ 确定要删除这个视频吗？\n\n此操作将删除：\n- 所有任务步骤\n- 视频文件和字幕文件\n- 数据库记录\n\n此操作无法恢复！')) {
      return;
    }

    setUploading(true);
    setError(null);
    setSuccess(null);

    try {
      const response = await apiFetch(`/videos/${videoId}`, {
        method: 'DELETE',
      });

      const data = await response.json();

      if (data.code === 200) {
        setSuccess('视频已删除，即将返回列表...');
        setTimeout(() => {
          // 返回列表页或刷新
          window.location.href = '/dashboard';
        }, 1500);
      } else {
        setError(data.message || '删除视频失败');
      }
    } catch (err: any) {
      console.error('删除视频失败:', err);
      setError('网络错误，请重试');
    } finally {
      setUploading(false);
    }
  };

  // 根据状态决定显示哪些操作按钮
  const canUploadVideo = ['200', '299'].includes(status);
  const canUploadSubtitle = ['300', '399'].includes(status);
  const isRunning = ['002', '201', '301'].includes(status);

  return (
    <div className="space-y-4">
      {/* 成功消息（统一展示一次，避免双卡片重复） */}
      {success && (
        <div className="p-3 bg-emerald-50 dark:bg-emerald-500/10 border border-emerald-200 dark:border-emerald-500/25 rounded-lg flex items-start space-x-2">
          <CheckCircle className="w-5 h-5 text-emerald-600 dark:text-emerald-400 flex-shrink-0 mt-0.5" />
          <span className="text-sm text-emerald-800 dark:text-emerald-300">{success}</span>
        </div>
      )}

      {/* 错误消息 */}
      {error && (
        <div className="p-3 bg-rose-50 dark:bg-rose-500/10 border border-rose-200 dark:border-rose-500/25 rounded-lg flex items-start space-x-2">
          <AlertCircle className="w-5 h-5 text-rose-600 dark:text-rose-400 flex-shrink-0 mt-0.5" />
          <span className="text-sm text-rose-800 dark:text-rose-300">{error}</span>
        </div>
      )}

      {/* 上传操作 */}
      {(canUploadVideo || canUploadSubtitle) && (
        <div className="glass-panel rounded-xl p-4">
          <h3 className="text-sm font-medium text-zinc-900 dark:text-zinc-100 mb-3 flex items-center">
            <Upload className="w-4 h-4 mr-2" />
            手动操作
          </h3>

          <div className="space-y-2">
            {/* 编辑投稿信息并上传视频按钮 */}
            {canUploadVideo && (
              <div>
                <button
                  type="button"
                  onClick={() => setUploadModalOpen(true)}
                  disabled={uploading}
                  className="w-full flex items-center justify-center space-x-2 px-4 py-2 bg-indigo-600 text-white rounded-lg hover:bg-indigo-500 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
                >
                  <SlidersHorizontal className="w-4 h-4" />
                  <span>编辑投稿信息 / 立即上传</span>
                </button>
                <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-1">
                  {status === '200' ? '上传前可逐视频修改标题、分区、标签、版权与字幕开关' : '可调整投稿信息后重新上传'}
                </p>
              </div>
            )}

            {/* 手动上传字幕按钮 */}
            {canUploadSubtitle && (
              <div>
                <button
                  onClick={handleManualUploadSubtitle}
                  disabled={uploading}
                  className="w-full flex items-center justify-center space-x-2 px-4 py-2 bg-indigo-600 text-white rounded-lg hover:bg-indigo-500 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
                >
                  {uploading ? (
                    <>
                      <Loader2 className="w-4 h-4 animate-spin" />
                      <span>处理中...</span>
                    </>
                  ) : (
                    <>
                      <FileText className="w-4 h-4" />
                      <span>立即上传字幕</span>
                    </>
                  )}
                </button>
                <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-1">
                  {status === '300' ? '视频已上传，可以立即上传字幕' : '字幕上传失败，可以重试'}
                </p>
              </div>
            )}
          </div>

          {/* 提示信息 */}
          <div className="mt-3 p-3 bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/25 rounded-lg">
            <p className="text-xs text-amber-800 dark:text-amber-300">
              💡 <strong>提示：</strong>手动上传会打断定时任务队列，建议只在紧急情况下使用。
            </p>
          </div>
        </div>
      )}

      {/* 删除操作 */}
      <div className="glass-panel rounded-xl border-rose-200 dark:border-rose-500/30 p-4">
        <h3 className="text-sm font-medium text-zinc-900 dark:text-zinc-100 mb-3 flex items-center">
          <Trash2 className="w-4 h-4 mr-2 text-rose-600 dark:text-rose-400" />
          危险操作
        </h3>

        <button
          onClick={handleDeleteVideo}
          disabled={uploading || isRunning}
          title={isRunning ? '任务正在执行中，暂不可删除' : '删除视频及本地文件'}
          className="w-full flex items-center justify-center space-x-2 px-4 py-2 bg-rose-600 text-white rounded-lg hover:bg-rose-500 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
        >
          {uploading ? (
            <>
              <Loader2 className="w-4 h-4 animate-spin" />
              <span>删除中...</span>
            </>
          ) : (
            <>
              <Trash2 className="w-4 h-4" />
              <span>删除视频</span>
            </>
          )}
        </button>

        <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-2">
          删除后将无法恢复，请谨慎操作
        </p>
      </div>

      <UploadConfigModal
        videoId={videoId}
        videoStatus={status}
        open={uploadModalOpen}
        onClose={() => setUploadModalOpen(false)}
        onSaved={() => {
          setSuccess('单视频投稿配置已保存');
          onSuccess?.();
        }}
        onUploaded={() => {
          setSuccess('视频上传任务已启动，请等待上传完成');
          setTimeout(() => onSuccess?.(), 1500);
        }}
      />
    </div>
  );
}
