import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Baby, ChevronRight, School } from 'lucide-react';
import { Alert, Badge, Button, Card, EmptyState, PageHeader, Spinner } from '../../ui';
import { useAsync } from '../../lib/useAsync';
import { ageOf, childrenApi } from './api';

/** Overview: one card per child with age, care level and school. */
export const ChildrenPage = () => {
  const { t } = useTranslation('children');
  const { data, loading, error } = useAsync(() => childrenApi.list(), []);

  return (
    <div>
      <PageHeader title={t('title')} icon={<Baby size={20} />} subtitle={t('subtitle')} />
      {error && <Alert tone="error">{error}</Alert>}
      {loading && !data && <Spinner />}
      {data && data.length === 0 && (
        <EmptyState
          icon={<Baby size={32} />}
          title={t('empty_title')}
          action={
            <Link to="/persons">
              <Button>{t('empty_action')}</Button>
            </Link>
          }
        >
          {t('empty_hint')}
        </EmptyState>
      )}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
        {data?.map((c) => {
          const age = ageOf(c.birth_date);
          return (
            <Link key={c.id} to={`/children/${c.id}`} className="block group">
              <Card className="h-full transition-colors group-hover:border-violet-300">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <h2 className="text-base font-semibold text-stone-900 truncate">{c.name}</h2>
                    <p className="text-sm text-stone-500">{age !== null ? t('age_years', { count: age }) : t('age_unknown')}</p>
                  </div>
                  <ChevronRight size={18} className="text-stone-300 mt-1 shrink-0" />
                </div>
                <div className="mt-3 flex flex-wrap gap-1.5">
                  {c.care_level && <Badge tone="violet">{t('care_level_short', { level: c.care_level })}</Badge>}
                  {c.school_or_kita && (
                    <Badge tone="sky">
                      <School size={12} /> {[c.school_or_kita, c.class_name].filter(Boolean).join(', ')}
                    </Badge>
                  )}
                </div>
              </Card>
            </Link>
          );
        })}
      </div>
    </div>
  );
};
