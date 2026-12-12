import api from '../api';

/** Downloads an API resource (PDF, CSV, ZIP) with the session cookie and saves it. */
export async function downloadFile(path: string, params?: Record<string, unknown>, fallbackName = 'download') {
  const res = await api.get<Blob>(path, { params, responseType: 'blob' });
  const disposition = String(res.headers['content-disposition'] || '');
  // filename* (RFC 5987) is percent-encoded; plain filename is literal text.
  const extended = /filename\*\s*=\s*UTF-8''([^;]+)/i.exec(disposition);
  const plain = /filename\s*=\s*"?([^";]+)"?/i.exec(disposition);
  let name = plain ? plain[1] : fallbackName;
  if (extended) {
    try {
      name = decodeURIComponent(extended[1]);
    } catch {
      /* keep the plain name */
    }
  }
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
