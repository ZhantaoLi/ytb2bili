import { useState, useEffect, useCallback } from 'react';
import { apiFetch } from '@/lib/api';

interface UserInfo {
  id: string;
  name: string;
  mid: string;
  avatar?: string;
  username?: string;
  email?: string;
}

/**
 * 认证Hook - 管理员登录 + Bilibili 账号
 */
export function useAuth() {
  const [user, setUser] = useState<UserInfo | null>(null);
  const [loading, setLoading] = useState(true);

  // 检查管理员登录状态
  const checkAdminAuth = useCallback(() => {
    const token = localStorage.getItem('admin_token');
    const userStr = localStorage.getItem('admin_user');
    
    if (token && userStr) {
      try {
        const adminUser = JSON.parse(userStr);
        return adminUser;
      } catch (e) {
        console.error('Failed to parse admin user:', e);
        localStorage.removeItem('admin_token');
        localStorage.removeItem('admin_user');
      }
    }
    return null;
  }, []);

  // 检查 Bilibili 登录状态
  const checkBilibiliAuthStatus = useCallback(async () => {
    try {
      const response = await apiFetch('/auth/status');
      const data = await response.json();
      
      if (data.code === 200 && data.data?.bilibili_connected && data.data?.bilibili_user) {
        return {
          id: data.data.bilibili_user.mid,
          name: data.data.bilibili_user.name,
          mid: data.data.bilibili_user.mid,
          avatar: data.data.bilibili_user.avatar,
        };
      }
    } catch (error) {
      console.error('检查 Bilibili 登录状态失败:', error);
    }
    return null;
  }, []);

  // 初始化：校验管理员 token 并加载 Bilibili 登录状态
  useEffect(() => {
    let active = true;
    const initialize = async () => {
      const adminUser = checkAdminAuth();

      if (adminUser) {
        try {
          const validateRes = await apiFetch('/auth/admin/validate');
          if (!validateRes.ok) {
            localStorage.removeItem('admin_token');
            localStorage.removeItem('admin_user');
            if (active) {
              setUser(null);
              setLoading(false);
            }
            return;
          }
        } catch (error) {
          console.error('校验管理员登录状态失败:', error);
        }

        const bilibiliUser = await checkBilibiliAuthStatus();
        if (active) {
          setUser({
            id: adminUser.id,
            name: adminUser.name || adminUser.username || 'Admin',
            mid: bilibiliUser?.mid || adminUser.id,
            avatar: bilibiliUser?.avatar || adminUser.avatar,
            username: adminUser.username,
            email: adminUser.email,
          });
        }
      }

      if (active) {
        setLoading(false);
      }
    };

    const onUnauthorized = () => {
      setUser(null);
    };
    window.addEventListener('auth:unauthorized', onUnauthorized);

    initialize();

    return () => {
      active = false;
      window.removeEventListener('auth:unauthorized', onUnauthorized);
    };
  }, [checkAdminAuth, checkBilibiliAuthStatus]);

  const handleLoginSuccess = (userData: UserInfo) => {
    setUser(userData);
  };

  const handleRefreshStatus = async () => {
    // 重新检查 Bilibili 登录状态
    const adminUser = checkAdminAuth();
    if (adminUser) {
      const bilibiliUser = await checkBilibiliAuthStatus();
      setUser({
        id: adminUser.id,
        name: adminUser.name || adminUser.username || 'Admin',
        mid: bilibiliUser?.mid || adminUser.id,
        avatar: bilibiliUser?.avatar || adminUser.avatar,
        username: adminUser.username,
        email: adminUser.email,
      });
    }
  };

  const handleLogout = async () => {
    try {
      // 仅退出管理员会话，避免误删服务端 Bilibili 登录存储影响后台上传
      await apiFetch('/auth/admin/logout', { method: 'POST' });
    } catch (error) {
      console.error('登出失败:', error);
    } finally {
      localStorage.removeItem('admin_token');
      localStorage.removeItem('admin_user');
      setUser(null);
    }
  };

  return {
    user,
    loading,
    handleLoginSuccess,
    handleRefreshStatus,
    handleLogout,
  };
}
