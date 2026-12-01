import { Suspense, useEffect } from 'react';
import { BrowserRouter, Routes, Route, Navigate, useRoutes } from 'react-router-dom';
import { Login } from './pages/Login';
import { Layout } from './components/Layout';
import { ProtectedRoute } from './components/ProtectedRoute';
import { AdminRoute } from './components/AdminRoute';
import { useAuthStore } from './store';
import './i18n';
import { lazyNamed } from './lib/lazyNamed';
import { Spinner } from './ui';
import { APP_ROUTES, APP_ROUTE_SEGMENTS } from './constants/routes';
import { featureRoutes } from './features/registry';

const Register = lazyNamed(() => import('./pages/Register'), 'Register');
const Timeline = lazyNamed(() => import('./pages/Timeline'), 'Timeline');
const Persons = lazyNamed(() => import('./pages/Persons'), 'Persons');
const Hashtags = lazyNamed(() => import('./pages/Hashtags'), 'Hashtags');
const Admin = lazyNamed(() => import('./pages/Admin'), 'Admin');
const Profile = lazyNamed(() => import('./pages/Profile'), 'Profile');
const FamilyPage = lazyNamed(() => import('./pages/Family'), 'FamilyPage');
const Notifications = lazyNamed(() => import('./pages/Notifications'), 'Notifications');
const InviteAccept = lazyNamed(() => import('./pages/InviteAccept'), 'InviteAccept');
const SharePublic = lazyNamed(() => import('./pages/SharePublic'), 'SharePublic');
// Unknown addresses inside the app go to the start page instead of an empty page.
const FeatureRoutes = () => useRoutes(featureRoutes) ?? <Navigate to={APP_ROUTES.ROOT} replace />;

function App() {
  const refresh = useAuthStore((s) => s.refresh);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return (
    <BrowserRouter>
      <Suspense fallback={<Spinner />}>
        <Routes>
          <Route path={APP_ROUTES.AUTH_LOGIN} element={<Login />} />
          <Route path={APP_ROUTES.AUTH_REGISTER} element={<Register />} />
          <Route path={APP_ROUTES.INVITE} element={<InviteAccept />} />
          <Route path={APP_ROUTES.SHARE} element={<SharePublic />} />

          <Route
            path={APP_ROUTES.ROOT}
            element={
              <ProtectedRoute>
                <Layout />
              </ProtectedRoute>
            }
          >
            <Route path={APP_ROUTE_SEGMENTS.JOURNAL} element={<Timeline />} />
            <Route path={APP_ROUTE_SEGMENTS.PERSONS} element={<Persons />} />
            <Route path={APP_ROUTE_SEGMENTS.HASHTAGS} element={<Hashtags />} />
            <Route path={APP_ROUTE_SEGMENTS.PROFILE} element={<Profile />} />
            <Route path={APP_ROUTE_SEGMENTS.FAMILY} element={<FamilyPage />} />
            <Route path={APP_ROUTE_SEGMENTS.NOTIFICATIONS} element={<Notifications />} />
            <Route
              path={APP_ROUTE_SEGMENTS.ADMIN}
              element={
                <AdminRoute>
                  <Admin />
                </AdminRoute>
              }
            />
            <Route index element={featureRoutes.find((route) => route.index)?.element} />
            <Route path="*" element={<FeatureRoutes />} />
          </Route>
          <Route path="*" element={<Navigate to={APP_ROUTES.ROOT} replace />} />
        </Routes>
      </Suspense>
    </BrowserRouter>
  );
}

export default App;
