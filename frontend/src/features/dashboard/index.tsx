import { LayoutDashboard } from 'lucide-react';
import type { FeatureModule } from '../types';
import { Dashboard } from './Dashboard';

const feature: FeatureModule = {
  routes: [{ index: true, element: <Dashboard /> }],
  nav: [{ to: '/', label: 'nav', ns: 'dashboard', icon: <LayoutDashboard size={17} />, section: 'overview', order: 0 }],
};

export default feature;
