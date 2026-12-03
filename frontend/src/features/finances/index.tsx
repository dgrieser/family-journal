import { Wallet } from 'lucide-react';
import type { FeatureModule } from '../types';
import { lazyNamed } from '../../lib/lazyNamed';
const FinancesPage = lazyNamed(() => import('./FinancesPage'), 'FinancesPage');

const feature: FeatureModule = {
  routes: [{ path: 'finances', element: <FinancesPage /> }],
  nav: [
    {
      to: '/finances',
      label: 'nav',
      ns: 'finances',
      icon: <Wallet size={17} />,
      section: 'records',
      order: 30,
      cap: 'finances',
    },
  ],
};

export default feature;
