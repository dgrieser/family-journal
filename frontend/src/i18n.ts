import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';

/**
 * Translations:
 * - namespace "translation" (default): src/locales/<lang>.json (core app texts)
 * - feature namespaces: src/locales/<lang>/<namespace>.json, used with useTranslation('<namespace>')
 */
const NAMESPACES = [
  'translation',
  'common',
  'family',
  'calendar',
  'campaigns',
  'children',
  'documents',
  'timetable',
  'lists',
  'handovers',
  'finances',
  'discussions',
  'incidents',
  'dashboard',
] as const;

const localeModules = import.meta.glob('./locales/**/*.json');

const resourcesBackend = {
  type: 'backend' as const,
  read(language: string, namespace: string, callback: (error: Error | null, data: unknown) => void) {
    const path = namespace === 'translation' ? `./locales/${language}.json` : `./locales/${language}/${namespace}.json`;
    const loader = localeModules[path];
    if (!loader) {
      callback(null, {});
      return;
    }
    loader()
      .then((module) => callback(null, (module as { default: unknown }).default))
      .catch((error: unknown) => {
        callback(error instanceof Error ? error : new Error('Failed to load locale'), null);
      });
  },
};

const storedLanguage = (() => {
  try {
    return localStorage.getItem('fj_lang');
  } catch {
    return null;
  }
})();

i18n
  .use(resourcesBackend)
  .use(initReactI18next)
  .init({
    lng: storedLanguage === 'en' ? 'en' : 'de',
    fallbackLng: 'en',
    defaultNS: 'translation',
    ns: [...NAMESPACES],
    interpolation: {
      escapeValue: false,
    },
  });

i18n.on('languageChanged', (lng) => {
  try {
    localStorage.setItem('fj_lang', lng);
  } catch {
    /* ignore */
  }
  document.documentElement.lang = lng;
});

export default i18n;
