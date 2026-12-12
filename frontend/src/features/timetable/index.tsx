import { School } from 'lucide-react';
import type { FeatureModule } from '../types';
import { lazyNamed } from '../../lib/lazyNamed';
const TimetablePage = lazyNamed(() => import('./TimetablePage'), 'TimetablePage');

const feature: FeatureModule = {
  routes: [{ path: 'timetable', element: <TimetablePage /> }],
  nav: [
    {
      to: '/timetable',
      label: 'nav',
      ns: 'timetable',
      icon: <School size={17} />,
      section: 'care',
      order: 30,
    },
  ],
};

export default feature;
