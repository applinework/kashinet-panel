import { lazy, useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Button,
  ConfigProvider,
  Layout,
  message,
  Modal,
  Result,
  Spin,
  Tooltip,
} from 'antd';
import {
  AreaChartOutlined,
  ArrowDownOutlined,
  ArrowUpOutlined,
  BarsOutlined,
  CalendarOutlined,
  CloudDownloadOutlined,
  CloudServerOutlined,
  CloudUploadOutlined,
  ControlOutlined,
  CopyOutlined,
  DatabaseOutlined,
  DesktopOutlined,
  EyeInvisibleOutlined,
  EyeOutlined,
  ForkOutlined,
  GlobalOutlined,
  PoweroffOutlined,
  QuestionCircleOutlined,
  ReloadOutlined,
  SwapOutlined,
  ThunderboltFilled,
  ToolOutlined,
} from '@ant-design/icons';

import {
  ClipboardManager,
  CPUFormatter,
  FileManager,
  HttpUtil,
  SizeFormatter,
  TimeFormatter,
} from '@/utils';
import { formatPanelVersion } from '@/lib/panel-version';
import { useTheme } from '@/hooks/useTheme';
import { useStatusQuery } from '@/api/queries/useStatusQuery';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { useAdmin } from '@/pg-ui/hooks/use-admin';
import { LazyMount } from '@/components/utility';
import { setMessageInstance } from '@/utils/messageBus';
import type { PanelUpdateInfo } from './PanelUpdateModal';
import './IndexPage.css';

const JsonEditor = lazy(() => import('@/components/form/JsonEditor'));
const PanelUpdateModal = lazy(() => import('./PanelUpdateModal'));
const LogModal = lazy(() => import('./LogModal'));
const BackupModal = lazy(() => import('./BackupModal'));
const SystemHistoryModal = lazy(() => import('./SystemHistoryModal'));
const XrayMetricsModal = lazy(() => import('./XrayMetricsModal'));
const XrayLogModal = lazy(() => import('./XrayLogModal'));
const VersionModal = lazy(() => import('./VersionModal'));

export default function IndexPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { status, fetched, fetchError, refresh } = useStatusQuery();
  const { isMobile } = useMediaQuery();
  const { admin } = useAdmin();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const [accessLogEnable, setAccessLogEnable] = useState(false);
  const [devChannelEnable, setDevChannelEnable] = useState(false);
  const [panelUpdateInfo, setPanelUpdateInfo] = useState<PanelUpdateInfo>({
    currentVersion: '',
    latestVersion: '',
    updateAvailable: false,
  });

  const basePath = window.X_UI_BASE_PATH || '';

  const [showIp, setShowIp] = useState(false);
  const [logsOpen, setLogsOpen] = useState(false);
  const [backupOpen, setBackupOpen] = useState(false);
  const [panelUpdateOpen, setPanelUpdateOpen] = useState(false);
  const [sysHistoryOpen, setSysHistoryOpen] = useState(false);
  const [xrayMetricsOpen, setXrayMetricsOpen] = useState(false);
  const [xrayLogsOpen, setXrayLogsOpen] = useState(false);
  const [versionOpen, setVersionOpen] = useState(false);
  const [configTextOpen, setConfigTextOpen] = useState(false);
  const [configText, setConfigText] = useState('');
  const [loading, setLoading] = useState(false);
  const [loadingTip, setLoadingTip] = useState(t('loading'));

  useEffect(() => {
    HttpUtil.post<{ accessLogEnable?: boolean; devChannelEnable?: boolean }>(
      '/panel/api/setting/defaultSettings',
    ).then((msg) => {
      if (msg?.success && msg.obj) {
        setAccessLogEnable(!!msg.obj.accessLogEnable);
        setDevChannelEnable(!!msg.obj.devChannelEnable);
      }
    });
    HttpUtil.get<PanelUpdateInfo>('/panel/api/server/getPanelUpdateInfo').then((msg) => {
      if (msg?.success && msg.obj) setPanelUpdateInfo(msg.obj);
    });
  }, []);

  const displayVersion = useMemo(
    () => window.X_UI_CUR_VER || panelUpdateInfo.currentVersion || '1.5.3',
    [panelUpdateInfo.currentVersion],
  );

  const setBusy = useCallback(({ busy, tip }: { busy: boolean; tip?: string }) => {
    setLoading(busy);
    if (tip) setLoadingTip(tip);
  }, []);

  const stopXray = useCallback(async () => {
    setLoading(true);
    try {
      await HttpUtil.post('/panel/api/server/stopXrayService');
      await refresh();
    } finally {
      setLoading(false);
    }
  }, [refresh]);

  const restartXray = useCallback(async () => {
    setLoading(true);
    try {
      await HttpUtil.post('/panel/api/server/restartXrayService');
      await refresh();
    } finally {
      setLoading(false);
    }
  }, [refresh]);

  async function handleChannelChange(dev: boolean) {
    const res = await HttpUtil.post('/panel/api/server/setUpdateChannel', { dev });
    if (!res?.success) return;
    setDevChannelEnable(dev);
    const msg = await HttpUtil.get<PanelUpdateInfo>('/panel/api/server/getPanelUpdateInfo');
    if (msg?.success && msg.obj) setPanelUpdateInfo(msg.obj);
  }

  async function openConfig() {
    setLoading(true);
    try {
      const msg = await HttpUtil.get('/panel/api/server/getConfigJson');
      if (!msg?.success) return;
      setConfigText(JSON.stringify(msg.obj, null, 2));
      setConfigTextOpen(true);
    } finally {
      setLoading(false);
    }
  }

  async function copyConfig() {
    const ok = await ClipboardManager.copyText(configText || '');
    if (ok) messageApi.success('Copied');
  }

  function downloadConfig() {
    FileManager.downloadTextFile(configText, 'config.json');
  }

  const adminName = admin?.username || 'Admin';
  const xrayState = status.xray.state;
  const isXrayRunning = xrayState === 'running';
  const xrayStateLabel =
    xrayState === 'running'
      ? t('pages.index.xrayStatusRunning')
      : xrayState === 'stop'
        ? t('pages.index.xrayStatusStop')
        : t('pages.index.xrayStatusError');

  const cpuPct = Math.min(100, Math.max(0, Math.round(status.cpu.percent)));
  const memPct = Math.min(100, Math.max(0, Math.round(status.mem.percent)));
  const swapPct = Math.min(100, Math.max(0, Math.round(status.swap.percent)));
  const diskPct = Math.min(100, Math.max(0, Math.round(status.disk.percent)));

  const pageClass = `index-page orb-dashboard ${isDark ? 'is-dark' : 'is-light'} ${isUltra ? 'is-ultra' : ''}`.trim();

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      <Layout className={pageClass}>
        <Layout.Content className="orb-dash-content">
          <Spin
            spinning={loading || !fetched}
            delay={200}
            description={loading ? loadingTip : t('loading')}
            size="large"
          >
            {!fetched ? (
              <div className="loading-spacer" />
            ) : fetchError ? (
              <Result
                status="error"
                title={t('somethingWentWrong')}
                subTitle={fetchError}
                extra={
                  <Button type="primary" onClick={refresh}>
                    {t('refresh')}
                  </Button>
                }
              />
            ) : (
              <div className="orb-bento-root">
                {/* Greeting & Uptime Filter Row */}
                <div className="orb-greeting-row orb-anim-1">
                  <h1 className="orb-greeting">
                    <span className="orb-greeting-strong">Welcome, </span>
                    <span className="orb-greeting-muted">{adminName}</span>
                  </h1>

                  <div className="orb-greeting-pills">
                    <div className="orb-date-pill" title="OS Uptime">
                      <CalendarOutlined className="orb-date-icon" />
                      <span>OS: {TimeFormatter.formatSecond(status.uptime)}</span>
                    </div>
                  </div>
                </div>

                {/* Main Bento Grid */}
                <div className="orb-bento-grid">
                  {/* LEFT COLUMN: Glowing Xray Emblem & 4 Resource Tile Progress Bars */}
                  <section className="orb-card orb-rank-card orb-anim-2">
                    <div className="orb-rank-top">
                      <span className="orb-card-eyebrow">SYSTEM HEALTH</span>
                      <Tooltip
                        title={
                          <div>
                            <div>
                              <b>{t('pages.index.logicalProcessors')}:</b> {status.logicalPro}
                            </div>
                            <div>
                              <b>{t('pages.index.frequency')}:</b>{' '}
                              {CPUFormatter.cpuSpeedFormat(status.cpuSpeedMhz)}
                            </div>
                          </div>
                        }
                      >
                        <span className="orb-help-dot">
                          <QuestionCircleOutlined />
                        </span>
                      </Tooltip>
                    </div>

                    {/* Glowing Central Rank Emblem */}
                    <div className="orb-emblem-block">
                      <div className={`orb-emblem-ring${isXrayRunning ? ' is-running' : ' is-stopped'}`}>
                        <div className="orb-emblem-spin" aria-hidden="true" />
                        <div className="orb-emblem-core">
                          <ThunderboltFilled />
                        </div>
                        <span className="orb-emblem-ribbon">{xrayStateLabel}</span>
                      </div>

                      <div className="orb-emblem-title">
                        <span>Xray Core: </span>
                        <b>v{status.xray.version || 'Unknown'}</b>
                      </div>
                      <div className="orb-emblem-next">
                        Panel: <span>{formatPanelVersion(displayVersion)}</span>
                      </div>
                    </div>

                    {/* 4 Full-Width Tile Progress Bars */}
                    <div className="orb-tiles">
                      <div className="orb-tile">
                        <div
                          className="orb-tile-fill orb-fill-violet"
                          style={{ width: `${cpuPct}%` }}
                        />
                        <div className="orb-tile-body">
                          <div className="orb-tile-icon orb-ico-violet">
                            <DesktopOutlined />
                          </div>
                          <div className="orb-tile-copy">
                            <span className="orb-tile-title">{t('pages.index.cpu')}</span>
                            <span className="orb-tile-sub">
                              {CPUFormatter.cpuCoreFormat(status.cpuCores)}
                            </span>
                          </div>
                          <span className="orb-tile-pct">{cpuPct}%</span>
                        </div>
                      </div>

                      <div className="orb-tile">
                        <div
                          className="orb-tile-fill orb-fill-magenta"
                          style={{ width: `${memPct}%` }}
                        />
                        <div className="orb-tile-body">
                          <div className="orb-tile-icon orb-ico-magenta">
                            <DatabaseOutlined />
                          </div>
                          <div className="orb-tile-copy">
                            <span className="orb-tile-title">{t('pages.index.memory')}</span>
                            <span className="orb-tile-sub">
                              {SizeFormatter.sizeFormat(status.mem.current)} /{' '}
                              {SizeFormatter.sizeFormat(status.mem.total)}
                            </span>
                          </div>
                          <span className="orb-tile-pct">{memPct}%</span>
                        </div>
                      </div>

                      <div className="orb-tile">
                        <div
                          className="orb-tile-fill orb-fill-cyan"
                          style={{ width: `${swapPct}%` }}
                        />
                        <div className="orb-tile-body">
                          <div className="orb-tile-icon orb-ico-cyan">
                            <SwapOutlined />
                          </div>
                          <div className="orb-tile-copy">
                            <span className="orb-tile-title">{t('pages.index.swap')}</span>
                            <span className="orb-tile-sub">
                              {SizeFormatter.sizeFormat(status.swap.current)} /{' '}
                              {SizeFormatter.sizeFormat(status.swap.total)}
                            </span>
                          </div>
                          <span className="orb-tile-pct">{swapPct}%</span>
                        </div>
                      </div>

                      <div className="orb-tile">
                        <div
                          className="orb-tile-fill orb-fill-teal"
                          style={{ width: `${diskPct}%` }}
                        />
                        <div className="orb-tile-body">
                          <div className="orb-tile-icon orb-ico-teal">
                            <CloudServerOutlined />
                          </div>
                          <div className="orb-tile-copy">
                            <span className="orb-tile-title">{t('pages.index.storage')}</span>
                            <span className="orb-tile-sub">
                              {SizeFormatter.sizeFormat(status.disk.current)} /{' '}
                              {SizeFormatter.sizeFormat(status.disk.total)}
                            </span>
                          </div>
                          <span className="orb-tile-pct">{diskPct}%</span>
                        </div>
                      </div>
                    </div>
                  </section>

                  {/* RIGHT COLUMN: 3 Stacked Tiers */}
                  <div className="orb-right-stack">
                    {/* Tier 1: 3 Equal KPI Stat Cards */}
                    <div className="orb-kpi-row orb-anim-3">
                      <div className="orb-card orb-kpi-card">
                        <div className="orb-kpi-head">
                          <span className="orb-kpi-label">{t('pages.index.sent')}</span>
                          <CloudUploadOutlined className="orb-kpi-ico orb-c-violet" />
                        </div>
                        <div className="orb-kpi-value">
                          {SizeFormatter.sizeFormat(status.netTraffic.sent)}
                        </div>
                        <div className="orb-kpi-sub">
                          <ArrowUpOutlined /> {SizeFormatter.sizeFormat(status.netIO.up)}/s
                        </div>
                      </div>

                      <div className="orb-card orb-kpi-card">
                        <div className="orb-kpi-head">
                          <span className="orb-kpi-label">{t('pages.index.received')}</span>
                          <CloudDownloadOutlined className="orb-kpi-ico orb-c-teal" />
                        </div>
                        <div className="orb-kpi-value">
                          {SizeFormatter.sizeFormat(status.netTraffic.recv)}
                        </div>
                        <div className="orb-kpi-sub">
                          <ArrowDownOutlined /> {SizeFormatter.sizeFormat(status.netIO.down)}/s
                        </div>
                      </div>

                      <div className="orb-card orb-kpi-card">
                        <div className="orb-kpi-head">
                          <span className="orb-kpi-label">{t('pages.index.connectionCount')}</span>
                          <SwapOutlined className="orb-kpi-ico orb-c-cyan" />
                        </div>
                        <div className="orb-kpi-value">
                          {status.tcpCount + status.udpCount}
                        </div>
                        <div className="orb-kpi-sub">
                          TCP {status.tcpCount} • UDP {status.udpCount}
                        </div>
                      </div>
                    </div>

                    {/* Tier 2: Full-Width 3D Cosmic Hero Banner */}
                    <div className="orb-hero-banner orb-anim-4">
                      <div className="orb-hero-orb orb-hero-orb-1" aria-hidden="true" />
                      <div className="orb-hero-orb orb-hero-orb-2" aria-hidden="true" />
                      <div className="orb-hero-ring" aria-hidden="true" />

                      <div className="orb-hero-top">
                        <div>
                          <div className="orb-hero-tag">KASHINET CORE ENGINE</div>
                          <h2 className="orb-hero-title">
                            Xray Uptime: {TimeFormatter.formatSecond(status.appStats.uptime)}
                          </h2>
                          <div className="orb-hero-ip-row">
                            <GlobalOutlined />
                            <span className={showIp ? 'orb-ip-clear' : 'orb-ip-blur'}>
                              {status.publicIP.ipv4 || 'N/A'}
                              {status.publicIP.ipv6 && status.publicIP.ipv6 !== 'N/A'
                                ? ` • ${status.publicIP.ipv6}`
                                : ''}
                            </span>
                            <button
                              type="button"
                              className="orb-ip-eye"
                              aria-label={t('pages.index.toggleIpVisibility')}
                              onClick={() => setShowIp((v) => !v)}
                            >
                              {showIp ? <EyeOutlined /> : <EyeInvisibleOutlined />}
                            </button>
                          </div>
                        </div>
                      </div>

                      <div className="orb-hero-actions">
                        <button type="button" className="orb-glass-btn" onClick={restartXray}>
                          <ReloadOutlined />
                          <span>{t('restart')}</span>
                        </button>
                        <button type="button" className="orb-glass-btn" onClick={stopXray}>
                          <PoweroffOutlined />
                          <span>{t('stop')}</span>
                        </button>
                        <button
                          type="button"
                          className="orb-glass-btn"
                          onClick={() => setVersionOpen(true)}
                        >
                          <ToolOutlined />
                          <span>v{status.xray.version || 'Xray'}</span>
                        </button>
                        <button
                          type="button"
                          className="orb-glass-btn orb-glass-btn-accent"
                          onClick={() => setBackupOpen(true)}
                        >
                          <CloudServerOutlined />
                          <span>{t('pages.index.backupTitle')}</span>
                        </button>
                      </div>
                    </div>

                    {/* Tier 3: Quick Telemetry & Tools List Card */}
                    <div className="orb-card orb-events-card orb-anim-5">
                      <div className="orb-events-head">
                        <span className="orb-card-eyebrow">TELEMETRY & MANAGEMENT</span>
                        <span className="orb-events-meta">
                          <ForkOutlined /> {status.appStats.threads} Threads •{' '}
                          {SizeFormatter.sizeFormat(status.appStats.mem)}
                        </span>
                      </div>

                      <div className="orb-event-list">
                        <div className="orb-event-row">
                          <div className="orb-event-left">
                            <span className="orb-event-dot orb-dot-violet" />
                            <div>
                              <div className="orb-event-title">{t('pages.index.charts', 'Charts')}</div>
                              <div className="orb-event-sub">
                                {t('pages.index.systemHistoryTitle')} &{' '}
                                {t('pages.index.xrayMetricsTitle')}
                              </div>
                            </div>
                          </div>
                          <div className="orb-event-btns">
                            <button
                              type="button"
                              className="orb-mini-btn"
                              onClick={() => setSysHistoryOpen(true)}
                            >
                              <AreaChartOutlined /> History
                            </button>
                            <button
                              type="button"
                              className="orb-mini-btn"
                              onClick={() => setXrayMetricsOpen(true)}
                            >
                              <AreaChartOutlined /> Metrics
                            </button>
                          </div>
                        </div>

                        <div className="orb-event-row">
                          <div className="orb-event-left">
                            <span className="orb-event-dot orb-dot-teal" />
                            <div>
                              <div className="orb-event-title">
                                {t('pages.index.logs')} & {t('pages.index.config')}
                              </div>
                              <div className="orb-event-sub">
                                Live panel logs, Xray access logs & JSON config inspector
                              </div>
                            </div>
                          </div>
                          <div className="orb-event-btns">
                            <button
                              type="button"
                              className="orb-mini-btn"
                              onClick={() => setLogsOpen(true)}
                            >
                              <BarsOutlined /> Logs
                            </button>
                            {accessLogEnable && (
                              <button
                                type="button"
                                className="orb-mini-btn"
                                onClick={() => setXrayLogsOpen(true)}
                              >
                                <BarsOutlined /> Xray
                              </button>
                            )}
                            <button type="button" className="orb-mini-btn" onClick={openConfig}>
                              <ControlOutlined /> Config
                            </button>
                          </div>
                        </div>

                        <div className="orb-event-row">
                          <div className="orb-event-left">
                            <span className="orb-event-dot orb-dot-magenta" />
                            <div>
                              <div className="orb-event-title">KashiNet Panel</div>
                              <div className="orb-event-sub">
                                Current version {formatPanelVersion(displayVersion)}
                                {panelUpdateInfo.updateAvailable
                                  ? ` • Update available (${formatPanelVersion(panelUpdateInfo.latestVersion)})`
                                  : ' • Up to date'}
                              </div>
                            </div>
                          </div>
                          <div className="orb-event-btns">
                            <button
                              type="button"
                              className="orb-mini-btn"
                              onClick={() => setPanelUpdateOpen(true)}
                            >
                              <CloudDownloadOutlined /> Version
                            </button>
                          </div>
                        </div>
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            )}
          </Spin>
        </Layout.Content>

        <LazyMount when={panelUpdateOpen}>
          <PanelUpdateModal
            open={panelUpdateOpen}
            info={panelUpdateInfo}
            devChannelEnable={devChannelEnable}
            onChannelChange={handleChannelChange}
            onClose={() => setPanelUpdateOpen(false)}
            onBusy={setBusy}
          />
        </LazyMount>
        <LazyMount when={logsOpen}>
          <LogModal open={logsOpen} onClose={() => setLogsOpen(false)} />
        </LazyMount>
        <LazyMount when={backupOpen}>
          <BackupModal
            open={backupOpen}
            basePath={basePath}
            onClose={() => setBackupOpen(false)}
            onBusy={setBusy}
          />
        </LazyMount>
        <LazyMount when={sysHistoryOpen}>
          <SystemHistoryModal
            open={sysHistoryOpen}
            status={status}
            onClose={() => setSysHistoryOpen(false)}
          />
        </LazyMount>
        <LazyMount when={xrayMetricsOpen}>
          <XrayMetricsModal open={xrayMetricsOpen} onClose={() => setXrayMetricsOpen(false)} />
        </LazyMount>
        <LazyMount when={xrayLogsOpen}>
          <XrayLogModal open={xrayLogsOpen} onClose={() => setXrayLogsOpen(false)} />
        </LazyMount>
        <LazyMount when={versionOpen}>
          <VersionModal
            open={versionOpen}
            status={status}
            onClose={() => setVersionOpen(false)}
            onBusy={setBusy}
          />
        </LazyMount>

        <LazyMount when={configTextOpen}>
          <Modal
            open={configTextOpen}
            title={t('pages.index.config')}
            width={isMobile ? '100%' : 900}
            style={
              isMobile ? { top: 20, maxWidth: 'calc(100vw - 16px)' } : { top: 20 }
            }
            onCancel={() => setConfigTextOpen(false)}
            footer={[
              <Button
                key="download"
                onClick={downloadConfig}
                size={isMobile ? 'small' : 'middle'}
                icon={<CloudDownloadOutlined />}
              >
                {isMobile ? 'Download' : 'config.json'}
              </Button>,
              <Button
                key="copy"
                type="primary"
                onClick={copyConfig}
                size={isMobile ? 'small' : 'middle'}
                icon={<CopyOutlined />}
              >
                Copy
              </Button>,
            ]}
          >
            <JsonEditor
              value={configText}
              onChange={setConfigText}
              minHeight={isMobile ? '300px' : 'calc(100vh - 220px)'}
              maxHeight={isMobile ? '70vh' : 'calc(100vh - 220px)'}
              readOnly
            />
          </Modal>
        </LazyMount>
      </Layout>
    </ConfigProvider>
  );
}
