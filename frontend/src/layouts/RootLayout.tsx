import { Component, Suspense, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, matchPath, Outlet, useLocation } from 'react-router';
import { Navigation } from './Navigation';
import { StatusMessage } from '@/components/StatusMessage';
import { Button } from '@/components/ui/button';
import { features } from '@/config/features';

class PageErrorBoundary extends Component<{ children: ReactNode; fallback: ReactNode }, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() { return { failed: true }; }

  render() { return this.state.failed ? this.props.fallback : this.props.children; }
}

// 根布局：顶部导航 + 路由出口（替代原来在 App.tsx 里手写的 <div className="app"> 包装）
export const RootLayout: React.FC = () => {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const feature = features.find(({ path }) => matchPath(path, pathname));
  return (
    <div className="app" data-page-width={feature?.wide ? 'wide' : undefined}>
      <Navigation />
      <PageErrorBoundary key={pathname} fallback={
        <main className="content-page">
          <div className="content-container">
            <StatusMessage tone="error" action={
              <Button asChild variant="outline"><Link to="/">{t('route.home')}</Link></Button>
            }>{t('route.failed')}</StatusMessage>
          </div>
        </main>
      }>
        <Suspense fallback={
          <main className="content-page" aria-busy="true">
            <div className="content-container">
              <StatusMessage tone="loading">{t('route.loading')}</StatusMessage>
            </div>
          </main>
        }>
          <Outlet />
        </Suspense>
      </PageErrorBoundary>
    </div>
  );
};
