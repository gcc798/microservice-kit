import axios, { type AxiosInstance, type AxiosRequestConfig } from 'axios';
import JSONbig from 'json-bigint';
import { message } from '@/components/ui';
import { DEFAULT_CLIENT_ID } from '@/constants/auth';
import type { CommonResp } from '@/types/api';
import { useAuthStore } from '@/store/auth';

const jsonBig = JSONbig({ storeAsString: true });
const authWhiteList = ['/login', '/logout', '/auth/refresh'];

let refreshPromise: Promise<void> | null = null;

function shouldSkipRefresh(url?: string) {
  return !url || authWhiteList.includes(url) || url.startsWith('/captcha/');
}

function redirectToLogin() {
  const target = `${window.location.pathname}${window.location.search}`;
  const redirect = encodeURIComponent(target);
  window.location.href = `/login?redirect=${redirect}`;
}

const service: AxiosInstance = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL,
  timeout: 30000,
  headers: {
    'Content-Type': 'application/json;charset=UTF-8',
  },
  transformResponse: [
    (data) => {
      if (typeof data !== 'string') {
        return data;
      }

      try {
        return jsonBig.parse(data);
      } catch {
        return data;
      }
    },
  ],
});

service.interceptors.request.use((config) => {
  const { accessToken } = useAuthStore.getState();

  config.headers.clientId = DEFAULT_CLIENT_ID;

  // 所有业务请求统一在这里补 Authorization，避免页面层重复处理登录态。
  if (accessToken) {
    config.headers.Authorization = `Bearer ${accessToken}`;
  }

  return config;
});

// HTTP 401 和业务 401 共用一次刷新。只有确定凭证失效时才清空登录态。
async function retryUnauthorized(config: AxiosRequestConfig & { retried?: boolean }) {
  const session = useAuthStore.getState();
  if (config.retried || !session.refreshToken) {
    session.clearAuthState();
    redirectToLogin();
    throw new Error('登录已失效');
  }

  if (!refreshPromise) {
    refreshPromise = session.refreshAccessToken().finally(() => {
      refreshPromise = null;
    });
  }

  try {
    await refreshPromise;
  } catch (error) {
    const code = axios.isAxiosError(error) ? error.response?.status : (error as { code?: number })?.code;
    if (code === 401 && session.refreshToken === useAuthStore.getState().refreshToken) {
      session.clearAuthState();
      redirectToLogin();
    }
    throw error;
  }

  const retry = { ...config, retried: true };
  return service.request(retry);
}

service.interceptors.response.use(
  async (response) => {
    if (
      response.config.responseType === 'blob' ||
      response.config.responseType === 'arraybuffer'
    ) {
      return response.data;
    }

    const payload = response.data as CommonResp<unknown>;

    if (!payload || typeof payload.code !== 'number') {
      return response.data;
    }

    // 业务接口统一返回 CommonResp，这里统一拆掉外层 data，
    // 让页面和 API 模块直接面对真正的业务数据结构。
    if (payload.code === 200) {
      return payload.data;
    }

    if (payload.code === 401 && !shouldSkipRefresh(response.config.url)) {
      return retryUnauthorized(response.config);
    }

    message.error(payload.msg || '请求失败');

    const error = new Error(payload.msg || '请求失败') as Error & { code?: number };
    error.code = payload.code;
    return Promise.reject(error);
  },
  (error) => {
    // 这里处理真正的网络错误或 HTTP 层异常，和上面的业务 code 分支互补。
    if (error.response?.status === 401 && !shouldSkipRefresh(error.config?.url)) {
      return retryUnauthorized(error.config);
    }

    if (error.response?.data?.msg) {
      message.error(error.response.data.msg);
    } else if (error.message) {
      message.error(error.message);
    } else {
      message.error('请求失败');
    }

    return Promise.reject(error);
  },
);

export const request = {
  get<T = unknown>(url: string, config?: AxiosRequestConfig) {
    return service.get<T, T>(url, config);
  },

  post<T = unknown>(url: string, data?: unknown, config?: AxiosRequestConfig) {
    return service.post<T, T>(url, data, config);
  },

  put<T = unknown>(url: string, data?: unknown, config?: AxiosRequestConfig) {
    return service.put<T, T>(url, data, config);
  },

  delete<T = unknown>(url: string, config?: AxiosRequestConfig) {
    return service.delete<T, T>(url, config);
  },
};
