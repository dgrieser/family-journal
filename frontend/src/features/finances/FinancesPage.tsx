import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Wallet } from 'lucide-react';
import api from '../../api';
import { Alert, PageHeader, Tabs } from '../../ui';
import { useAsync } from '../../lib/useAsync';
import { useCan } from '../../store';
import { useMembers } from '../lists/useMembers';
import { ExpensesTab } from './ExpensesTab';
import { PlansTab } from './PlansTab';
import { ReportTab } from './ReportTab';
import type { Category } from './types';
import { splitMembers } from './utils';

type Tab = 'expenses' | 'plans' | 'report';

export const FinancesPage = () => {
  const { t } = useTranslation('finances');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const [tab, setTab] = useState<Tab>('expenses');
  const members = splitMembers(useMembers());
  const categories = useAsync(() => (can('finances') ? api.get<Category[]>('/expense-categories').then((r) => r.data) : Promise.resolve([])), []);

  if (!can('finances')) return <Alert tone="warning">{tc('no_permission')}</Alert>;

  return (
    <div className="max-w-4xl">
      <PageHeader title={t('title')} icon={<Wallet size={20} />} subtitle={t('subtitle')} />
      <Tabs
        value={tab}
        onChange={setTab}
        items={[
          { value: 'expenses' as const, label: t('tab_expenses') },
          { value: 'plans' as const, label: t('tab_plans') },
          { value: 'report' as const, label: t('tab_report') },
        ]}
      />
      {tab === 'expenses' && <ExpensesTab categories={categories.data ?? []} members={members} reloadCategories={() => void categories.reload()} />}
      {tab === 'plans' && <PlansTab categories={categories.data ?? []} members={members} />}
      {tab === 'report' && <ReportTab />}
    </div>
  );
};
