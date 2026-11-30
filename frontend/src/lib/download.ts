import api from '../api';

/** Downloads an API resource (PDF, CSV, ZIP) with the session cookie and saves it. */
export async function downloadFile(path: string, params?: Record<string, unknown>, fallbackName = 'download') {
  const res = await api.get<Blob>(path, { params, responseType: 'blob' });
  const disposition = String(res.headers['content-disposition'] || '');
  const match = /filename="?([^";]+)"?/i.exec(disposition);
  const name = match ? decodeURIComponent(match[1]) : fallbackName;
  const url = URL.createObjectURL(res.data);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** URL for viewing a file inline (img src, iframe). Same-origin, uses the session cookie. */
export const apiUrl = (path: string) => `/api/v1${path.startsWith('/') ? path : `/${path}`}`;
