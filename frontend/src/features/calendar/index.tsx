import { CalendarDays } from 'lucide-react';
import type { FeatureModule } from '../types';
import { lazyNamed } from '../../lib/lazyNamed';
const CalendarPage = lazyNamed(() => import('./CalendarPage'), 'CalendarPage');

const feature: FeatureModule = {
  routes: [{ path: 'calendar', element: <CalendarPage /> }],
  nav: [
    {
      to: '/calendar',
      label: 'nav',
      ns: 'calendar',
      icon: <CalendarDays size={17} />,
      section: 'overview',
      order: 20,
      cap: 'calendar.read',
    },
  ],
};

export default feature;
