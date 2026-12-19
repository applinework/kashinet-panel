import { useCallback, useMemo, useState } from 'react';
import type { ComponentType } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Drawer, Popover, Tooltip } from 'antd';
import {
  ApiOutlined,
  CloseOutlined,
  ClusterOutlined,
  DashboardOutlined,
  DownOutlined,
  ExportOutlined,
  GlobalOutlined,
  ImportOutlined,
  LogoutOutlined,
  MenuOutlined,
  MoonOutlined,
  SafetyOutlined,
  SettingOutlined,
  SunOutlined,
  SwapOutlined,
  TagsOutlined,
  TeamOutlined,
  ThunderboltFilled,
  ToolOutlined,
  UserSwitchOutlined,
} from '@ant-design/icons';

import { HttpUtil } from '@/utils';
import { pauseAnimationsUntilLeave, useTheme } from '@/hooks/useTheme';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import { useAdmin } from '@/pg-ui/hooks/use-admin';
import { ensurePgAdminI18n } from '@/pg-ui/i18n/admin-pages-bridge';
import { canAccessRoute } from '@/pg-ui/utils/rbac';
import './AppSidebar.css';

const LOGOUT_KEY = '__logout__';

ensurePgAdminI18n();

type IconName =
  | 'apidocs'
  | 'dashboard'
  | 'inbound'
  | 'team'
  | 'groups'
  | 'admins'
  | 'roles'
  | 'setting'
  | 'tool'
  | 'cluster'
  | 'hosts'
  | 'logout'
  | 'outbound'
  | 'routing';

type NavItem = {
  key: string;
  icon: IconName;
  title: string;
  dockLabel?: string;
  inBottomDock?: boolean;
};

const iconByName: Record<IconName, ComponentType> = {
  apidocs: ApiOutlined,
  dashboard: DashboardOutlined,
  inbound: ImportOutlined,
  team: TeamOutlined,
  groups: TagsOutlined,
  admins: UserSwitchOutlined,
  roles: SafetyOutlined,
  setting: SettingOutlined,
  tool: ToolOutlined,
  cluster: ClusterOutlined,
  hosts: GlobalOutlined,
  logout: LogoutOutlined,
  outbound: ExportOutlined,
  routing: SwapOutlined,
};

export default function AppSidebar() {
  const { t } = useTranslation();
  const { isDark, isUltra, toggleTheme, toggleUltra } = useTheme();
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  const { nodes: sidebarNodes } = useNodesQuery();
  const { admin } = useAdmin();

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [moreOpen, setMoreOpen] = useState(false);
  const [nodesPopOpen, setNodesPopOpen] = useState(false);

  const currentTheme: 'light' | 'dark' = isDark ? 'dark' : 'light';

  const canShowMenuKey = useCallback(
    (key: string) => {
      if (key === LOGOUT_KEY) return true;
      if (!admin) return false;
      return canAccessRoute(admin, key);
    },
    [admin],
  );

  const allNavItems = useMemo<NavItem[]>(
    () => [
      { key: '/', icon: 'dashboard', title: t('menu.dashboard'), dockLabel: 'Overview', inBottomDock: true },
      { key: '/inbounds', icon: 'inbound', title: t('menu.inbounds'), dockLabel: 'Inbounds', inBottomDock: true },
      { key: '/clients', icon: 'team', title: t('menu.clients'), dockLabel: 'Clients', inBottomDock: true },
      { key: '/nodes', icon: 'cluster', title: t('menu.nodes'), dockLabel: 'Nodes', inBottomDock: true },
      { key: '/hosts', icon: 'hosts', title: t('menu.hosts', { defaultValue: 'Hosts' }), dockLabel: 'Hosts', inBottomDock: true },
      { key: '/admins', icon: 'admins', title: t('admins.title', { defaultValue: 'Admins' }), dockLabel: 'Admins', inBottomDock: true },
      { key: '/settings', icon: 'setting', title: t('menu.settings'), dockLabel: 'Settings', inBottomDock: true },
      { key: '/groups', icon: 'groups', title: t('menu.groups') },
      { key: '/admin-roles', icon: 'roles', title: t('adminRoles.title', { defaultValue: 'Admin Roles' }) },
      { key: '/outbound', icon: 'outbound', title: t('menu.outbounds') },
      { key: '/routing', icon: 'routing', title: t('menu.routing') },
      { key: '/xray', icon: 'tool', title: t('menu.xray') },
      { key: '/api-docs', icon: 'apidocs', title: t('menu.apiDocs') },
    ],
    [t],
  );

  const visibleItems = useMemo(
    () => allNavItems.filter((item) => canShowMenuKey(item.key)),
    [allNavItems, canShowMenuKey],
  );

  const railItems = useMemo(() => visibleItems.slice(0, 7), [visibleItems]);
  const moreItems = useMemo(() => visibleItems.slice(7), [visibleItems]);
  const bottomDockItems = useMemo(
    () => visibleItems.filter((item) => item.inBottomDock),
    [visibleItems],
  );

  const activePath = pathname === '' ? '/' : pathname;

  const openLink = useCallback(
    async (key: string) => {
      setMoreOpen(false);
      setNodesPopOpen(false);
      setDrawerOpen(false);
      if (key === LOGOUT_KEY) {
        await HttpUtil.post('/logout');
        window.location.href = window.X_UI_BASE_PATH || '/';
        return;
      }
      navigate(key);
    },
    [navigate],
  );

  const onNightModeToggle = useCallback(() => {
    pauseAnimationsUntilLeave('aura-theme-btn');
    if (isUltra) toggleUltra();
    toggleTheme();
  }, [isUltra, toggleUltra, toggleTheme]);

  const nodesPopoverContent = (
    <div className="aura-pop-menu">
      <div className="aura-pop-title">NODES</div>
      <button
        type="button"
        className={`aura-pop-item${activePath === '/nodes' ? ' is-active' : ''}`}
        onClick={() => openLink('/nodes')}
      >
        <span className="aura-dot" style={{ background: '#a855f7' }} />
        <span>Manage Nodes</span>
      </button>
      <button
        type="button"
        className={`aura-pop-item${activePath === '/inbounds' && search === '?node=0' ? ' is-active' : ''}`}
        onClick={() => openLink('/inbounds?node=0')}
      >
        <span className="aura-dot" style={{ background: '#38bdf8' }} />
        <span>Local Panel</span>
      </button>
      {sidebarNodes
        .filter((n) => n.enable && n.id > 0)
        .map((n) => {
          const nodeName = n.name || `#${n.id}`;
          const key = `/inbounds?node=${n.id}`;
          const isAct = activePath === '/inbounds' && search === `?node=${n.id}`;
          return (
            <button
              key={n.id}
              type="button"
              className={`aura-pop-item${isAct ? ' is-active' : ''}`}
              onClick={() => openLink(key)}
            >
              <span
                className="aura-dot"
                style={{ background: n.status === 'online' ? '#4ade80' : '#f87171' }}
              />
              <span>
                {n.latencyMs && n.latencyMs > 0 ? `${nodeName} (${n.latencyMs}ms)` : nodeName}
              </span>
            </button>
          );
        })}
    </div>
  );

  const morePopoverContent = (
    <div className="aura-pop-menu">
      <div className="aura-pop-title">MORE TOOLS</div>
      {moreItems.map((item) => {
        const Icon = iconByName[item.icon];
        const isAct = activePath === item.key;
        return (
          <button
            key={item.key}
            type="button"
            className={`aura-pop-item${isAct ? ' is-active' : ''}`}
            onClick={() => openLink(item.key)}
          >
            <Icon />
            <span>{item.title}</span>
          </button>
        );
      })}
      <div className="aura-pop-divider" />
      <button
        type="button"
        className="aura-pop-item is-danger"
        onClick={() => openLink(LOGOUT_KEY)}
      >
        <LogoutOutlined />
        <span>{t('logout')}</span>
      </button>
    </div>
  );

  return (
    <div className={`ant-sidebar aura-nav-host${isDark ? ' is-dark' : ' is-light'}`}>
      {/* 1. LEFT VERTICAL FLOATING GLASS ICON CAPSULE DOCK (Glassy Dashboard V2) */}
      <aside className="aura-left-rail-wrap">
        <nav className="aura-left-rail" aria-label="Main navigation">
          <Tooltip title="KashiNet Panel" placement="right" rootClassName="gs-glass-tooltip">
            <button
              type="button"
              className="aura-brand-dot"
              onClick={() => openLink('/')}
              aria-label="KashiNet Home"
            >
              <ThunderboltFilled />
            </button>
          </Tooltip>

          <div className="aura-rail-items">
            {railItems.map((item) => {
              const Icon = iconByName[item.icon];
              const isActive =
                item.key === '/'
                  ? activePath === '/'
                  : activePath === item.key ||
                    (item.key === '/nodes' && activePath === '/inbounds' && search.includes('node='));

              if (item.key === '/nodes' && sidebarNodes.length > 0) {
                return (
                  <Popover
                    key={item.key}
                    open={nodesPopOpen}
                    onOpenChange={setNodesPopOpen}
                    content={nodesPopoverContent}
                    placement="right"
                    trigger="click"
                    rootClassName="aura-glass-popover"
                  >
                    <Tooltip title={item.title} placement="right" rootClassName="gs-glass-tooltip">
                      <button
                        type="button"
                        className={`aura-rail-btn${isActive ? ' is-active' : ''}`}
                        aria-label={item.title}
                      >
                        <Icon />
                      </button>
                    </Tooltip>
                  </Popover>
                );
              }

              return (
                <Tooltip
                  key={item.key}
                  title={item.title}
                  placement="right"
                  rootClassName="gs-glass-tooltip"
                >
                  <button
                    type="button"
                    className={`aura-rail-btn${isActive ? ' is-active' : ''}`}
                    aria-label={item.title}
                    onClick={() => openLink(item.key)}
                  >
                    <Icon />
                  </button>
                </Tooltip>
              );
            })}
          </div>

          <Popover
            open={moreOpen}
            onOpenChange={setMoreOpen}
            content={morePopoverContent}
            placement="rightBottom"
            trigger="click"
            rootClassName="aura-glass-popover"
          >
            <Tooltip title="More & Logout" placement="right" rootClassName="gs-glass-tooltip">
              <button
                type="button"
                className={`aura-rail-btn aura-rail-chevron${moreOpen ? ' is-open' : ''}`}
                aria-label="More menu items"
              >
                <DownOutlined />
              </button>
            </Tooltip>
          </Popover>
        </nav>
      </aside>

      {/* 2. BOTTOM CENTERED FLOATING HORIZONTAL GLASS PILL DOCK */}
      <div className="aura-bottom-dock-wrap">
        <nav className="aura-bottom-dock" aria-label="Quick navigation">
          {bottomDockItems.map((item) => {
            const isActive = item.key === '/' ? activePath === '/' : activePath === item.key;
            return (
              <button
                key={item.key}
                type="button"
                className={`aura-dock-tab${isActive ? ' is-active' : ''}`}
                onClick={() => openLink(item.key)}
              >
                {item.dockLabel || item.title}
              </button>
            );
          })}
          <Tooltip
            title={isDark ? 'Switch to Light' : 'Switch to Dark'}
            placement="top"
            rootClassName="gs-glass-tooltip"
          >
            <button
              id="aura-theme-btn"
              type="button"
              className="aura-dock-util"
              aria-label="Toggle theme"
              onClick={onNightModeToggle}
            >
              {isDark ? <SunOutlined /> : <MoonOutlined />}
            </button>
          </Tooltip>
        </nav>
      </div>

      {/* 3. MOBILE FLOATING GLASS DRAWER */}
      <Drawer
        placement="left"
        closable={false}
        open={drawerOpen}
        rootClassName={`gs-mobile-drawer ${currentTheme}`}
        size={272}
        styles={{
          wrapper: { padding: 0, background: 'transparent', boxShadow: 'none' },
          body: { padding: 10, display: 'flex', flexDirection: 'column', height: '100%', background: 'transparent' },
          header: { display: 'none' },
        }}
        onClose={() => setDrawerOpen(false)}
      >
        <div className={`aura-mobile-glass${isDark ? ' is-dark' : ''}`}>
          <div className="aura-mobile-head">
            <div className="aura-mobile-brand">
              <span className="aura-brand-dot">
                <ThunderboltFilled />
              </span>
              <span>KASHINET</span>
            </div>
            <button
              type="button"
              className="aura-mobile-close"
              aria-label={t('close')}
              onClick={() => setDrawerOpen(false)}
            >
              <CloseOutlined />
            </button>
          </div>
          <div className="aura-mobile-list">
            {visibleItems.map((item) => {
              const Icon = iconByName[item.icon];
              const isActive = item.key === '/' ? activePath === '/' : activePath === item.key;
              return (
                <button
                  key={item.key}
                  type="button"
                  className={`aura-mobile-item${isActive ? ' is-active' : ''}`}
                  onClick={() => openLink(item.key)}
                >
                  <Icon />
                  <span>{item.title}</span>
                </button>
              );
            })}
          </div>
          <button
            type="button"
            className="aura-mobile-item is-danger"
            onClick={() => openLink(LOGOUT_KEY)}
          >
            <LogoutOutlined />
            <span>{t('logout')}</span>
          </button>
        </div>
      </Drawer>

      {!drawerOpen && (
        <button
          className="drawer-handle"
          type="button"
          aria-label={t('menu.openMenu')}
          onClick={() => setDrawerOpen(true)}
        >
          <MenuOutlined />
        </button>
      )}
    </div>
  );
}
