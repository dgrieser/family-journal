import { BookUser, PhoneCall } from 'lucide-react';
import type { FeatureModule } from '../types';
import { CampaignsPage } from './pages/CampaignsPage';
import { CampaignDetailPage } from './pages/CampaignDetailPage';
import { ContactsPage } from './pages/ContactsPage';
import { ContactDetailPage } from './pages/ContactDetailPage';

const feature: FeatureModule = {
  routes: [
    { path: 'campaigns', element: <CampaignsPage /> },
    { path: 'campaigns/:id', element: <CampaignDetailPage /> },
    { path: 'contacts', element: <ContactsPage /> },
    { path: 'contacts/:id', element: <ContactDetailPage /> },
  ],
  nav: [
    {
      to: '/campaigns',
      label: 'nav',
      ns: 'campaigns',
      icon: <PhoneCall size={17} />,
      section: 'organize',
      order: 10,
      cap: 'campaigns.read',
    },
    {
      to: '/contacts',
      label: 'nav_contacts',
      ns: 'campaigns',
      icon: <BookUser size={17} />,
      section: 'organize',
      order: 15,
      cap: 'campaigns.read',
    },
  ],
};

export default feature;
