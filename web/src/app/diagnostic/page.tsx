'use client';

import { useEffect, useState } from 'react';
import { getApiBaseUrl, getFullApiBaseUrl, apiFetch } from '@/lib/api';

export default function DiagnosticPage() {
  const [apiUrl, setApiUrl] = useState('');
  const [fullBaseUrl, setFullBaseUrl] = useState('');
  const [apiBaseUrl, setApiBaseUrl] = useState('/api/v1');
  const [testResult, setTestResult] = useState<any>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setApiUrl(process.env.NEXT_PUBLIC_API_URL || 'Not Set');
    setFullBaseUrl(getFullApiBaseUrl());
    setApiBaseUrl(getApiBaseUrl());
  }, []);

  const testDirectCall = async () => {
    setError(null);
    setTestResult(null);
    try {
      const fullUrl = getFullApiBaseUrl();
      const response = await fetch(`${fullUrl}/api/v1/auth/status`, {
        credentials: 'include',
        headers: typeof window !== 'undefined' && localStorage.getItem('admin_token')
          ? { Authorization: `Bearer ${localStorage.getItem('admin_token')}` }
          : undefined,
      });
      const text = await response.text();
      let data: any = text;
      try {
        data = JSON.parse(text);
      } catch {
        // non-JSON response
      }
      if (!response.ok) {
        setError(`Direct Call HTTP ${response.status}: ${typeof data === 'string' ? data : JSON.stringify(data)}`);
        return;
      }
      setTestResult({ type: 'Direct Call', status: response.status, data });
    } catch (err: any) {
      setError(`Direct Call Error: ${err.message}`);
    }
  };

  const testProxyCall = async () => {
    setError(null);
    setTestResult(null);
    try {
      const response = await apiFetch('/auth/status');
      const text = await response.text();
      let data: any = text;
      try {
        data = JSON.parse(text);
      } catch {
        // non-JSON response
      }
      if (!response.ok) {
        setError(`Proxy Call HTTP ${response.status}: ${typeof data === 'string' ? data : JSON.stringify(data)}`);
        return;
      }
      setTestResult({ type: 'Proxy Call', status: response.status, data });
    } catch (err: any) {
      setError(`Proxy Call Error: ${err.message}`);
    }
  };

  const testAPIClient = async () => {
    setError(null);
    setTestResult(null);
    try {
      const { authApi } = await import('@/lib/api');
      const data = await authApi.getUserStatus();
      setTestResult({ type: 'API Client', data });
    } catch (err: any) {
      setError(`API Client Error: ${err.message}`);
    }
  };

  return (
    <div className="min-h-screen p-4 md:p-8">
      <div className="max-w-4xl mx-auto space-y-6">
        <h1 className="text-2xl md:text-3xl font-bold text-zinc-900 dark:text-zinc-100">API Diagnostic Tool</h1>

        <div className="glass-panel rounded-2xl p-6">
          <h2 className="text-lg font-semibold text-zinc-900 dark:text-zinc-100 mb-4">Environment Variables</h2>
          <div className="space-y-2">
            <p className="font-mono text-sm text-zinc-700 dark:text-zinc-300">
              <span className="font-semibold text-zinc-900 dark:text-zinc-100">NEXT_PUBLIC_API_URL:</span> {apiUrl}
            </p>
          </div>
        </div>

        <div className="glass-panel rounded-2xl p-6">
          <h2 className="text-lg font-semibold text-zinc-900 dark:text-zinc-100 mb-4">Test API Calls</h2>
          <div className="space-y-3">
            <button
              onClick={testDirectCall}
              className="w-full px-4 py-2.5 bg-indigo-600 text-white rounded-xl hover:bg-indigo-500 transition-colors text-sm font-medium"
            >
              Test Direct Call ({fullBaseUrl || '...'}/api/v1/auth/status)
            </button>
            <button
              onClick={testProxyCall}
              className="w-full px-4 py-2.5 bg-emerald-600 text-white rounded-xl hover:bg-emerald-500 transition-colors text-sm font-medium"
            >
              Test Unified API Call ({apiBaseUrl}/auth/status)
            </button>
            <button
              onClick={testAPIClient}
              className="w-full px-4 py-2.5 bg-zinc-700 text-white rounded-xl hover:bg-zinc-600 dark:bg-zinc-800 dark:hover:bg-zinc-700 transition-colors text-sm font-medium"
            >
              Test API Client (authApi.getUserStatus)
            </button>
          </div>
        </div>

        {testResult && (
          <div className="rounded-2xl border border-emerald-200 dark:border-emerald-500/25 bg-emerald-50/90 dark:bg-emerald-500/10 p-6">
            <h3 className="text-base font-semibold text-emerald-900 dark:text-emerald-300 mb-2">
              Success: {testResult.type}
            </h3>
            <pre className="bg-white/90 dark:bg-zinc-950/70 text-zinc-800 dark:text-zinc-200 p-4 rounded-xl border border-emerald-200/70 dark:border-zinc-800 overflow-auto text-xs">
              {JSON.stringify(testResult.data, null, 2)}
            </pre>
          </div>
        )}

        {error && (
          <div className="rounded-2xl border border-rose-200 dark:border-rose-500/25 bg-rose-50/90 dark:bg-rose-500/10 p-6">
            <h3 className="text-base font-semibold text-rose-900 dark:text-rose-300 mb-2">Error</h3>
            <p className="text-sm text-rose-800 dark:text-rose-200">{error}</p>
          </div>
        )}

        <div className="rounded-2xl border border-indigo-200 dark:border-indigo-500/25 bg-indigo-50/80 dark:bg-indigo-500/10 p-6">
          <h3 className="text-base font-semibold text-indigo-900 dark:text-indigo-300 mb-2">Instructions</h3>
          <ol className="list-decimal list-inside space-y-1.5 text-sm text-indigo-800 dark:text-indigo-200/90">
            <li>Make sure the backend server is running on port 8096</li>
            <li>Test the direct call first to verify backend connectivity</li>
            <li>If direct call works but proxy fails, restart the Next.js dev server</li>
            <li>Check browser console for CORS errors</li>
            <li>Verify .env.local has NEXT_PUBLIC_API_URL set correctly</li>
          </ol>
        </div>
      </div>
    </div>
  );
}
