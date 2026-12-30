import { useCallback, useMemo, useState } from 'react';
import { ConfigProvider, Dropdown, Layout } from 'antd';
import type { MenuProps } from 'antd';
import { Outlet, useLocation } from 'react-router';
import {
  BellOutlined,
  DatabaseOutlined,
  GlobalOutlined,
  MoonOutlined,
  SunOutlined,
} from '@ant-design/icons';

import { useWebSocketBridge } from '@/api/websocketBridge';
import { usePageTitle } from '@/hooks/usePageTitle';
import { pauseAnimationsUntilLeave, useTheme } from '@/hooks/useTheme';
import { useAdmin } from '@/pg-ui/hooks/use-admin';
import { LanguageManager } from '@/utils';
import AppSidebar from '@/layouts/AppSidebar';
import './PanelLayout.css';

const ROUTE_TITLES: Record<string, string> = {
  '/': 'Dashboard',
  '/inbounds': 'Inbounds',
  '/clients': 'Clients',
  '/groups': 'Groups',
  '/nodes': 'Nodes',
  '/hosts': 'Hosts',
  '/admins': 'Admins',
  '/admin-roles': 'Admin Roles',
  '/ops': 'مرکز عملیات هوشمند / Smart Ops Hub',
  '/outbound': 'Outbounds',
  '/routing': 'Routing',
  '/settings': 'Panel Settings',
  '/xray': 'Xray Configs',
  '/api-docs': 'API Docs',
};

export default function PanelLayout() {
  useWebSocketBridge();
  usePageTitle();
  const { isDark, isUltra, toggleTheme, toggleUltra, antdThemeConfig } = useTheme();
  const { admin } = useAdmin();
  const { pathname } = useLocation();
  const [lang, setLang] = useState<string>(() => LanguageManager.getLanguage());
  const [wiping, setWiping] = useState(false);

  const currentLangObj = useMemo(() => {
    const list = LanguageManager.supportedLanguages as { value: string; name: string; icon: string }[];
    return list.find((l) => l.value === lang) || list[0];
  }, [lang]);

  const langItems = useMemo<MenuProps['items']>(
    () =>
      (LanguageManager.supportedLanguages as { value: string; name: string; icon: string }[]).map((l) => ({
        key: l.value,
        label: (
          <span className="orb-lang-item">
            <span>{l.icon}</span>
            <span>{l.name}</span>
          </span>
        ),
      })),
    [],
  );

  const onLangSelect = useCallback<NonNullable<MenuProps['onClick']>>(({ key }) => {
    const next = String(key);
    setLang(next);
    LanguageManager.setLanguage(next);
  }, []);

  const handleThemeToggle = useCallback(() => {
    setWiping(true);
    pauseAnimationsUntilLeave('orb-theme-btn');
    if (isUltra) toggleUltra();
    toggleTheme();
    window.setTimeout(() => setWiping(false), 520);
  }, [isUltra, toggleUltra, toggleTheme]);

  const adminName = admin?.username || 'Admin';
  const adminInitial = adminName.charAt(0).toUpperCase();
  const canDownloadMyBackup = Boolean(
    admin?.canDownloadBackup ||
      admin?.can_download_backup ||
      admin?.role?.is_owner ||
      admin?.role?.ownerRole ||
      admin?.role?.owner_role,
  );
  const pageTitle = ROUTE_TITLES[pathname] || 'KashiNet';

  return (
    <ConfigProvider theme={antdThemeConfig}>
      <Layout
        hasSider
        className={`orb-shell${isDark ? ' is-dark' : ' is-light'}${wiping ? ' is-wiping' : ''}`}
      >
        <AppSidebar />
        <Layout className="orb-main-col">
          <header className="orb-topbar">
            <div className="orb-topbar-left">
              <span className="orb-page-pill">{pageTitle}</span>
              <Dropdown
                menu={{ items: langItems, selectable: true, selectedKeys: [lang], onClick: onLangSelect }}
                trigger={['click']}
                placement="bottomLeft"
              >
                <button type="button" className="orb-pill-btn">
                  <GlobalOutlined className="orb-pill-icon" />
                  <span>{currentLangObj?.value?.split('-')[0]?.toUpperCase() || 'EN'}</span>
                </button>
              </Dropdown>
            </div>

            <div className="orb-topbar-right">
              {canDownloadMyBackup && (
                <button
                  type="button"
                  className="orb-pill-btn"
                  title="Download My DB Backup"
                  onClick={() => {
                    window.location.href = `${window.X_UI_BASE_PATH || ''}panel/api/admins/backup`;
                  }}
                >
                  <DatabaseOutlined className="orb-pill-icon" />
                  <span>Backup</span>
                </button>
              )}
              <button
                id="orb-theme-btn"
                type="button"
                className="orb-icon-btn"
                aria-label="Toggle theme"
                title={isDark ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
                onClick={handleThemeToggle}
              >
                {isDark ? <MoonOutlined /> : <SunOutlined />}
              </button>

              <div className="orb-bell-wrap" title="System Active">
                <BellOutlined />
                <span className="orb-bell-badge" />
              </div>

              <div className="orb-user-chip">
                <span className="orb-user-name">{adminName}</span>
                <span className="orb-user-avatar">{adminInitial}</span>
              </div>
            </div>
          </header>

          <div className="orb-outlet-wrap">
            <Outlet />
          </div>
        </Layout>
        {wiping && <div className="orb-theme-wipe" aria-hidden="true" />}
      </Layout>
    </ConfigProvider>
  );
}
