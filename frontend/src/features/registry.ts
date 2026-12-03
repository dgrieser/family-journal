import type { FeatureModule, NavItem, ShareViewProps } from './types';
import type { ComponentType } from 'react';
import dashboard from './dashboard';
import calendar from './calendar';
import campaigns from './campaigns';
import children from './children';
import documents from './documents';
import timetable from './timetable';
import lists from './lists';
import handovers from './handovers';
import finances from './finances';
import discussions from './discussions';
import incidents from './incidents';

export const features: FeatureModule[] = [dashboard, calendar, campaigns, children, documents, timetable, lists, handovers, finances, discussions, incidents];

export const featureRoutes = features.flatMap((f) => f.routes);

export const featureNav: NavItem[] = features.flatMap((f) => f.nav);

export const shareViews: Record<string, ComponentType<ShareViewProps>> = Object.assign({}, ...features.map((f) => f.shareViews ?? {}));
