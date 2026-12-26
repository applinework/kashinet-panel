import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  Col,
  Divider,
  Form,
  Input,
  InputNumber,
  Row,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
} from 'antd';
import {
  ApiOutlined,
  CheckCircleOutlined,
  DeleteOutlined,
  GlobalOutlined,
  MobileOutlined,
  RadarChartOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SafetyOutlined,
  SwapOutlined,
} from '@ant-design/icons';
import { useTranslation } from 'react-i18next';
import { HttpUtil } from '@/utils';

const { Title, Text } = Typography;
const JSON_OPTS = { headers: { 'Content-Type': 'application/json' } };

type ApiMsg<T = unknown> = { success?: boolean; msg?: string; obj?: T };

type OpsNodeHealth = {
  id: number;
  name: string;
  address: string;
  port: number;
  enable: boolean;
  status: string;
  latencyMs: number;
  lastHeartbeat: number;
  xrayVersion: string;
};

type OpsOutboundHealth = {
  tag: string;
  protocol: string;
  source: string;
  status: string;
  tunIp?: string;
  detail?: string;
};

type OpsFailoverPair = {
  primaryTag: string;
  backupTag: string;
  activeTag: string;
  consecutiveFails: number;
  lastSwitchAt: number;
  lastStatus: string;
};

type OpsFailoverConfig = {
  enabled: boolean;
  failureThreshold: number;
  telegramAlert: boolean;
  pairs: OpsFailoverPair[];
};

type HealthSnapshot = {
  checkedAt: number;
  nodes: OpsNodeHealth[];
  outbounds: OpsOutboundHealth[];
  failover: OpsFailoverConfig;
};

type ServiceProbe = {
  service: string;
  status: string;
  httpCode: number;
  latencyMs: number;
};

type InspectResult = {
  tag: string;
  protocol: string;
  exitIp: string;
  country: string;
  countryCode: string;
  isp: string;
  pingMs: number;
  downloadMbps?: number;
  mtu?: number;
  services: ServiceProbe[];
  error?: string;
};

type BalancerView = {
  tag: string;
  selector: string[];
  strategy: string;
  fallbackTag: string;
};

type LiveClient = {
  email: string;
  ips: string[];
  ipCount: number;
  maxIps: number;
  violating: boolean;
  state: string;
  strikes: number;
  unbanAt: number;
  totalBytes: number;
};

type TopConsumer = {
  email: string;
  up: number;
  down: number;
  totalUsed: number;
  limitBytes: number;
  enable: boolean;
};

type AbuseConfig = {
  enabled: boolean;
  defaultMaxIps: number;
  telegramAlert: boolean;
  tempDisableMinutes: number;
  autoBanStrikes: number;
};

type AbuseSnapshot = {
  config: AbuseConfig;
  liveClients: LiveClient[];
  topConsumers: TopConsumer[];
  totalIps: number;
  flaggedCount: number;
  bannedCount: number;
};

type DomainEntry = {
  id: string;
  domain: string;
  role: string;
  port: number;
  note: string;
  sslValid: boolean;
  sslExpiresAt: number;
  sslDaysLeft: number;
  sslIssuer: string;
  lastCheckedAt: number;
  lastError: string;
};

type CleanIPConfig = {
  enabled: boolean;
  mode: string;
  targetDomains: string[];
  cleanIps: string[];
};

type SubDeviceTelemetry = {
  id: number;
  subId: string;
  eventType: string;
  appName: string;
  deviceModel: string;
  deviceOs: string;
  osVersion: string;
  hasHwid: boolean;
  lastIp: string;
  isp: string;
  countryCode: string;
  copiedConfig: boolean;
  fetchCount: number;
  lastSeen: number;
};

type LiveConnectionView = {
  ip: string;
  source: 'sub_verified' | 'copied_direct';
  deviceModel: string;
  deviceOs: string;
  appName: string;
  isp: string;
  countryCode: string;
};

type DeviceMonitorUserRow = {
  subId: string;
  emails: string[];
  subDevices: SubDeviceTelemetry[];
  liveConnections: LiveConnectionView[];
  liveCount: number;
  subDeviceCount: number;
  copiedCount: number;
};

type OpenVPNLivePeer = {
  inboundId: number;
  inboundTag: string;
  clientName: string;
  realAddress: string;
  virtualIp: string;
  bytesRx: number;
  bytesTx: number;
  connectedAt: string;
};

type DeviceMonitorSnapshot = {
  totalSubDevices: number;
  totalLiveIps: number;
  totalCopiedDirectConnections: number;
  multiDeviceUsers: number;
  users: DeviceMonitorUserRow[];
  openvpnLivePeers: OpenVPNLivePeer[];
};

function fmtBytes(b: number): string {
  if (!b || b <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let v = b;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 2)} ${units[i]}`;
}

export default function OpsPage() {
  const { i18n } = useTranslation();
  const isFa = (i18n.language || '').toLowerCase().startsWith('fa');

  const [health, setHealth] = useState<HealthSnapshot | null>(null);
  const [failoverForm] = Form.useForm<OpsFailoverConfig>();
  const [balancers, setBalancers] = useState<BalancerView[]>([]);
  const [balancerForm] = Form.useForm();
  const [inspectTag, setInspectTag] = useState<string>('');
  const [inspecting, setInspecting] = useState(false);
  const [inspectResult, setInspectResult] = useState<InspectResult | null>(null);

  const [abuse, setAbuse] = useState<AbuseSnapshot | null>(null);
  const [abuseForm] = Form.useForm<AbuseConfig>();

  const [domains, setDomains] = useState<DomainEntry[]>([]);
  const [newDomainForm] = Form.useForm();
  const [swapForm] = Form.useForm();
  const [cleanIPForm] = Form.useForm();
  const [devices, setDevices] = useState<DeviceMonitorSnapshot | null>(null);
  const [deviceQuery, setDeviceQuery] = useState('');

  const [loading, setLoading] = useState(false);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [hRes, bRes, aRes, dRes, cRes, devRes] = await Promise.all([
        HttpUtil.get('/panel/api/ops/health/snapshot') as Promise<ApiMsg<HealthSnapshot>>,
        HttpUtil.get('/panel/api/ops/balancers') as Promise<ApiMsg<BalancerView[]>>,
        HttpUtil.get('/panel/api/ops/abuse/snapshot') as Promise<ApiMsg<AbuseSnapshot>>,
        HttpUtil.get('/panel/api/ops/domains') as Promise<ApiMsg<DomainEntry[]>>,
        HttpUtil.get('/panel/api/ops/cleanIPs') as Promise<ApiMsg<CleanIPConfig>>,
        HttpUtil.get(`/panel/api/ops/devices/snapshot?q=${encodeURIComponent(deviceQuery)}`) as Promise<ApiMsg<DeviceMonitorSnapshot>>,
      ]);
      if (devRes?.obj) setDevices(devRes.obj);
      if (hRes?.obj) {
        setHealth(hRes.obj);
        failoverForm.setFieldsValue(hRes.obj.failover);
        if (!inspectTag && hRes.obj.outbounds?.length) {
          setInspectTag(hRes.obj.outbounds[0].tag);
        }
      }
      if (Array.isArray(bRes?.obj)) setBalancers(bRes.obj);
      if (aRes?.obj) {
        setAbuse(aRes.obj);
        abuseForm.setFieldsValue(aRes.obj.config);
      }
      if (Array.isArray(dRes?.obj)) setDomains(dRes.obj);
      if (cRes?.obj) {
        cleanIPForm.setFieldsValue({
          enabled: cRes.obj.enabled,
          mode: cRes.obj.mode,
          targetDomainsText: (cRes.obj.targetDomains || []).join('\n'),
          cleanIpsText: (cRes.obj.cleanIps || []).join('\n'),
        });
      }
    } finally {
      setLoading(false);
    }
  }, [abuseForm, cleanIPForm, deviceQuery, failoverForm, inspectTag]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const outboundOptions = (health?.outbounds || []).map((o) => ({ label: `${o.tag} (${o.protocol})`, value: o.tag }));

  const saveFailover = async (values: OpsFailoverConfig) => {
    const res = (await HttpUtil.post('/panel/api/ops/health/failover', values, JSON_OPTS)) as ApiMsg<OpsFailoverConfig>;
    if (res?.success) {
      message.success(isFa ? 'تنظیمات Failover ذخیره شد' : 'Failover config saved');
      void loadAll();
    }
  };

  const runFailoverNow = async () => {
    const res = (await HttpUtil.post('/panel/api/ops/health/checkNow', {}, JSON_OPTS)) as ApiMsg<HealthSnapshot>;
    if (res?.success && res.obj) {
      setHealth(res.obj);
      message.success(isFa ? 'بررسی سلامت انجام شد' : 'Health check completed');
    }
  };

  const quickSwitch = async (fromTag: string, toTag: string) => {
    const res = (await HttpUtil.post('/panel/api/ops/health/switch', { fromTag, toTag }, JSON_OPTS)) as ApiMsg<{ changedRules: number }>;
    if (res?.success) {
      message.success(isFa ? `مسیر ${res.obj?.changedRules ?? 0} رول جابه‌جا شد` : `Switched ${res.obj?.changedRules ?? 0} rule(s)`);
      void loadAll();
    }
  };

  const runInspect = async () => {
    if (!inspectTag) return;
    setInspecting(true);
    try {
      const res = (await HttpUtil.post('/panel/api/ops/outbound/inspect', { tag: inspectTag }, JSON_OPTS)) as ApiMsg<InspectResult>;
      if (res?.obj) setInspectResult(res.obj);
    } finally {
      setInspecting(false);
    }
  };

  const saveBalancer = async (values: { tag: string; selector: string[]; strategy: string; fallbackTag?: string }) => {
    const res = (await HttpUtil.post('/panel/api/ops/balancers', values, JSON_OPTS)) as ApiMsg<BalancerView[]>;
    if (res?.success) {
      setBalancers(res.obj || []);
      balancerForm.resetFields();
      message.success(isFa ? 'Load Balancer ذخیره شد' : 'Load Balancer saved');
    }
  };

  const removeBalancer = async (tag: string) => {
    const res = (await HttpUtil.delete(`/panel/api/ops/balancers/${encodeURIComponent(tag)}`)) as ApiMsg<BalancerView[]>;
    if (res?.success) {
      setBalancers(res.obj || []);
      message.success(isFa ? 'حذف شد' : 'Deleted');
    }
  };

  const saveAbuseConfig = async (values: AbuseConfig) => {
    const res = (await HttpUtil.post('/panel/api/ops/abuse/config', values, JSON_OPTS)) as ApiMsg<AbuseConfig>;
    if (res?.success) {
      message.success(isFa ? 'تنظیمات ضدسوءاستفاده ذخیره شد' : 'Anti-abuse config saved');
      void loadAll();
    }
  };

  const runAbuseNow = async () => {
    const res = (await HttpUtil.post('/panel/api/ops/abuse/checkNow', {}, JSON_OPTS)) as ApiMsg<AbuseSnapshot>;
    if (res?.success && res.obj) {
      setAbuse(res.obj);
      message.success(isFa ? 'بررسی ضدسوءاستفاده انجام شد' : 'Anti-abuse check completed');
    }
  };

  const unbanClient = async (email: string) => {
    const res = (await HttpUtil.post('/panel/api/ops/abuse/unban', { email }, JSON_OPTS)) as ApiMsg;
    if (res?.success) {
      message.success(isFa ? `کاربر ${email} رفع مسدودی شد` : `Unbanned ${email}`);
      void loadAll();
    }
  };

  const addDomain = async (values: { domain: string; role: string; port?: number; note?: string }) => {
    const next: DomainEntry[] = [
      ...domains,
      {
        id: `dom-${Date.now()}`,
        domain: values.domain.trim(),
        role: values.role || 'cdn',
        port: values.port || 443,
        note: values.note || '',
        sslValid: false,
        sslExpiresAt: 0,
        sslDaysLeft: 0,
        sslIssuer: '',
        lastCheckedAt: 0,
        lastError: '',
      },
    ];
    const res = (await HttpUtil.post('/panel/api/ops/domains', next, JSON_OPTS)) as ApiMsg<DomainEntry[]>;
    if (res?.success) {
      setDomains(res.obj || next);
      newDomainForm.resetFields();
      message.success(isFa ? 'دامنه اضافه شد' : 'Domain added');
    }
  };

  const removeDomain = async (id: string) => {
    const next = domains.filter((d) => d.id !== id);
    const res = (await HttpUtil.post('/panel/api/ops/domains', next, JSON_OPTS)) as ApiMsg<DomainEntry[]>;
    if (res?.success) setDomains(res.obj || next);
  };

  const checkSSL = async (domain: string, port: number) => {
    const res = (await HttpUtil.post('/panel/api/ops/domains/checkSSL', { domain, port }, JSON_OPTS)) as ApiMsg<DomainEntry[]>;
    if (res?.success && res.obj) {
      setDomains(res.obj);
      message.success(isFa ? 'وضعیت SSL به‌روزرسانی شد' : 'SSL checked');
    }
  };

  const handleSwapDomain = async (values: { oldDomain: string; newDomain: string }) => {
    const res = (await HttpUtil.post('/panel/api/ops/domains/swap', values, JSON_OPTS)) as ApiMsg<{
      inboundsUpdated: number;
      hostsUpdated: number;
      settingsUpdated: number;
    }>;
    if (res?.success) {
      message.success(
        isFa
          ? `انجام شد: ${res.obj?.inboundsUpdated ?? 0} اینباند، ${res.obj?.hostsUpdated ?? 0} هاست، ${res.obj?.settingsUpdated ?? 0} تنظیم ساب`
          : `Swapped: ${res.obj?.inboundsUpdated ?? 0} inbounds, ${res.obj?.hostsUpdated ?? 0} hosts, ${res.obj?.settingsUpdated ?? 0} settings`,
      );
      swapForm.resetFields();
    }
  };

  const saveCleanIPs = async (values: { enabled: boolean; mode: string; targetDomainsText?: string; cleanIpsText?: string }) => {
    const payload: CleanIPConfig = {
      enabled: Boolean(values.enabled),
      mode: values.mode || 'round_robin',
      targetDomains: (values.targetDomainsText || '').split('\n').map((s) => s.trim()).filter(Boolean),
      cleanIps: (values.cleanIpsText || '').split('\n').map((s) => s.trim()).filter(Boolean),
    };
    const res = (await HttpUtil.post('/panel/api/ops/cleanIPs', payload, JSON_OPTS)) as ApiMsg<CleanIPConfig>;
    if (res?.success) {
      message.success(isFa ? 'تنظیمات IP تمیز ذخیره شد' : 'Clean IP config saved');
    }
  };

  return (
    <div style={{ padding: 16, direction: isFa ? 'rtl' : 'ltr' }}>
      <Row justify="space-between" align="middle" style={{ marginBottom: 16 }}>
        <Col>
          <Title level={4} style={{ margin: 0 }}>
            <RadarChartOutlined /> {isFa ? 'مرکز عملیات هوشمند (Smart Ops Hub)' : 'Smart Ops Hub'}
          </Title>
          <Text type="secondary">
            {isFa
              ? 'مانیتورینگ نود و Failover، تست Outbound و Load Balancer، ضدسوءاستفاده و مدیریت دامنه / IP تمیز'
              : 'Fleet Health & Failover, Outbound Inspector & Load Balancer, Anti-Abuse Guard, and Domain / Clean IP Manager'}
          </Text>
        </Col>
        <Col>
          <Button icon={<ReloadOutlined />} onClick={() => void loadAll()} loading={loading}>
            {isFa ? 'به‌روزرسانی' : 'Refresh'}
          </Button>
        </Col>
      </Row>

      <Tabs
        defaultActiveKey="devices"
        items={[
          {
            key: 'devices',
            label: (
              <span>
                <MobileOutlined /> {isFa ? 'مانیتورینگ ساب و دستگاه‌ها' : 'Sub & Device Monitor'}
              </span>
            ),
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Row gutter={[12, 12]}>
                  <Col xs={12} md={6}><Card size="small"><Text type="secondary">{isFa ? 'دستگاه‌های لینک ساب' : 'Sub Devices'}</Text><Title level={3} style={{ margin: 0 }}>{devices?.totalSubDevices ?? 0}</Title></Card></Col>
                  <Col xs={12} md={6}><Card size="small"><Text type="secondary">{isFa ? 'اتصالات زنده فعلی' : 'Live IPs'}</Text><Title level={3} style={{ margin: 0 }}>{devices?.totalLiveIps ?? 0}</Title></Card></Col>
                  <Col xs={12} md={6}><Card size="small"><Text type="secondary">{isFa ? 'کانفیگ کپی‌شده (خارج از ساب)' : 'Copied Direct'}</Text><Title level={3} style={{ margin: 0, color: (devices?.totalCopiedDirectConnections ?? 0) > 0 ? '#ff4d4f' : undefined }}>{devices?.totalCopiedDirectConnections ?? 0}</Title></Card></Col>
                  <Col xs={12} md={6}><Card size="small"><Text type="secondary">{isFa ? 'کاربران چنددستگاهی' : 'Multi-Device Users'}</Text><Title level={3} style={{ margin: 0 }}>{devices?.multiDeviceUsers ?? 0}</Title></Card></Col>
                </Row>
                <Card
                  size="small"
                  title={isFa ? 'تفکیک دقیق دستگاه‌های ساب و کانفیگ‌های کپی‌شده مستقیم' : 'Exact Device Breakdown (Sub vs Copied Config)'}
                  extra={
                    <Input.Search
                      allowClear
                      placeholder={isFa ? 'جستجو با ایمیل یا subId...' : 'Search email / subId...'}
                      style={{ width: 240 }}
                      onSearch={(v) => {
                        setDeviceQuery(v);
                        void loadAll();
                      }}
                    />
                  }
                >
                  <Table
                    size="small"
                    rowKey="subId"
                    dataSource={devices?.users || []}
                    columns={[
                      {
                        title: isFa ? 'کاربر' : 'Client',
                        render: (_, r) => (
                          <div>
                            <strong>{(r.emails || []).join(', ') || r.subId}</strong>
                            <div><Text type="secondary" style={{ fontSize: 11 }}>{r.subId}</Text></div>
                          </div>
                        ),
                      },
                      {
                        title: isFa ? 'دستگاه‌های واردکننده ساب (مدل دقیق)' : 'Sub Devices (Exact Model)',
                        render: (_, r) =>
                          (r.subDevices || []).length === 0 ? (
                            <Tag>{isFa ? 'هیچ درخواستی روی ساب ثبت نشده' : 'No sub fetch'}</Tag>
                          ) : (
                            <Space direction="vertical" size={4}>
                              {r.subDevices.map((d) => (
                                <div key={d.id}>
                                  <Tag color={d.copiedConfig ? 'orange' : 'blue'}>
                                    {d.deviceModel || (isFa ? `نامشخص در هدر ${d.appName}` : `Not sent by ${d.appName}`)}
                                    {d.deviceOs ? ` | ${d.deviceOs} ${d.osVersion}` : ''}
                                  </Tag>
                                  <Tag>{d.appName}</Tag>
                                  {d.isp && <Tag color="cyan">{d.isp}{d.countryCode ? ` (${d.countryCode})` : ''}</Tag>}
                                  {d.copiedConfig && <Tag color="gold">{isFa ? 'کپی از صفحه ساب' : 'Copied'}</Tag>}
                                </div>
                              ))}
                            </Space>
                          ),
                      },
                      {
                        title: isFa ? 'متصل زنده (ساب در مقابل کپی مستقیم)' : 'Live Connected',
                        render: (_, r) => (
                          <Space direction="vertical" size={4}>
                            <Text style={{ fontSize: 12 }}>
                              {isFa
                                ? `جمع: ${r.liveCount} | کپی مستقیم: ${r.copiedCount}`
                                : `Total: ${r.liveCount} | Copied direct: ${r.copiedCount}`}
                            </Text>
                            {(r.liveConnections || []).map((c) => (
                              <Tag key={c.ip} color={c.source === 'copied_direct' ? 'red' : 'green'}>
                                {c.source === 'copied_direct'
                                  ? `${isFa ? 'کپی مستقیم' : 'Copied'}: ${c.ip}${c.isp ? ` (${c.isp})` : ''}`
                                  : `${isFa ? 'ساب' : 'Sub'}: ${c.deviceModel || c.appName} (${c.ip})`}
                              </Tag>
                            ))}
                          </Space>
                        ),
                      },
                    ]}
                  />
                </Card>
                {(devices?.openvpnLivePeers || []).length > 0 && (
                  <Card size="small" title={isFa ? 'کاربران آنلاین OpenVPN' : 'Live OpenVPN Peers'}>
                    <Table
                      size="small"
                      rowKey={(r) => `${r.inboundId}-${r.clientName}-${r.realAddress}`}
                      pagination={false}
                      dataSource={devices?.openvpnLivePeers || []}
                      columns={[
                        { title: 'Inbound', dataIndex: 'inboundTag' },
                        { title: isFa ? 'کاربر' : 'Client', dataIndex: 'clientName' },
                        { title: 'Real IP', dataIndex: 'realAddress' },
                        { title: 'Tun IP', dataIndex: 'virtualIp' },
                        { title: 'RX', dataIndex: 'bytesRx', render: fmtBytes },
                        { title: 'TX', dataIndex: 'bytesTx', render: fmtBytes },
                      ]}
                    />
                  </Card>
                )}
              </Space>
            ),
          },
          {
            key: 'health',
            label: (
              <span>
                <RadarChartOutlined /> {isFa ? 'مانیتورینگ و Failover' : 'Health & Failover'}
              </span>
            ),
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Card
                  size="small"
                  title={isFa ? 'وضعیت نودها' : 'Nodes Health'}
                  extra={
                    <Button size="small" type="primary" onClick={() => void runFailoverNow()}>
                      {isFa ? 'بررسی سلامت الان' : 'Run Check Now'}
                    </Button>
                  }
                >
                  <Table
                    size="small"
                    rowKey="id"
                    pagination={false}
                    dataSource={health?.nodes || []}
                    columns={[
                      { title: isFa ? 'نام' : 'Name', dataIndex: 'name' },
                      { title: isFa ? 'آدرس' : 'Address', render: (_, r) => `${r.address}:${r.port}` },
                      {
                        title: isFa ? 'وضعیت' : 'Status',
                        dataIndex: 'status',
                        render: (s: string) => (
                          <Tag color={s === 'online' ? 'green' : s === 'offline' ? 'red' : 'default'}>{s}</Tag>
                        ),
                      },
                      { title: isFa ? 'پینگ' : 'Latency', dataIndex: 'latencyMs', render: (v: number) => `${v || 0} ms` },
                      { title: 'Xray', dataIndex: 'xrayVersion' },
                    ]}
                  />
                </Card>

                <Card size="small" title={isFa ? 'وضعیت Outboundها (شامل OpenVPN)' : 'Outbounds Health'}>
                  <Table
                    size="small"
                    rowKey="tag"
                    pagination={false}
                    dataSource={health?.outbounds || []}
                    columns={[
                      { title: 'Tag', dataIndex: 'tag' },
                      { title: isFa ? 'پروتکل' : 'Protocol', dataIndex: 'protocol' },
                      { title: isFa ? 'منبع' : 'Source', dataIndex: 'source', render: (v: string) => <Tag>{v}</Tag> },
                      {
                        title: isFa ? 'وضعیت' : 'Status',
                        dataIndex: 'status',
                        render: (s: string) => (
                          <Tag color={s === 'running' || s === 'configured' ? 'green' : s === 'error' ? 'red' : 'orange'}>
                            {s}
                          </Tag>
                        ),
                      },
                      { title: 'Tun IP', dataIndex: 'tunIp' },
                      {
                        title: isFa ? 'عملیات' : 'Action',
                        render: (_, r) =>
                          outboundOptions.length > 1 ? (
                            <Button
                              size="small"
                              icon={<SwapOutlined />}
                              onClick={() => {
                                const backup = outboundOptions.find((o) => o.value !== r.tag);
                                if (backup) void quickSwitch(r.tag, backup.value);
                              }}
                            >
                              {isFa ? 'جابه‌جایی سریع' : 'Quick Switch'}
                            </Button>
                          ) : null,
                      },
                    ]}
                  />
                </Card>

                <Card size="small" title={isFa ? 'قوانین Auto-Failover' : 'Auto-Failover Policy'}>
                  <Form form={failoverForm} layout="vertical" onFinish={(v) => void saveFailover(v)}>
                    <Row gutter={16}>
                      <Col xs={24} md={8}>
                        <Form.Item name="enabled" label={isFa ? 'فعال‌سازی Failover خودکار' : 'Enable Auto-Failover'} valuePropName="checked">
                          <Switch />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={8}>
                        <Form.Item name="failureThreshold" label={isFa ? 'آستانه خطای متوالی' : 'Failure Threshold'}>
                          <InputNumber min={1} max={20} style={{ width: '100%' }} />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={8}>
                        <Form.Item name="telegramAlert" label={isFa ? 'هشدار تلگرام' : 'Telegram Alert'} valuePropName="checked">
                          <Switch />
                        </Form.Item>
                      </Col>
                    </Row>
                    <Form.List name="pairs">
                      {(fields, { add, remove }) => (
                        <>
                          {fields.map(({ key, name, ...rest }) => (
                            <Row key={key} gutter={8} align="middle" style={{ marginBottom: 8 }}>
                              <Col xs={10}>
                                <Form.Item {...rest} name={[name, 'primaryTag']} noStyle>
                                  <Select placeholder={isFa ? 'اوتباند اصلی' : 'Primary Tag'} options={outboundOptions} style={{ width: '100%' }} />
                                </Form.Item>
                              </Col>
                              <Col xs={10}>
                                <Form.Item {...rest} name={[name, 'backupTag']} noStyle>
                                  <Select placeholder={isFa ? 'اوتباند جایگزین' : 'Backup Tag'} options={outboundOptions} style={{ width: '100%' }} />
                                </Form.Item>
                              </Col>
                              <Col xs={4}>
                                <Button danger icon={<DeleteOutlined />} onClick={() => remove(name)} />
                              </Col>
                            </Row>
                          ))}
                          <Space>
                            <Button onClick={() => add({ primaryTag: '', backupTag: '' })}>
                              {isFa ? '+ افزودن جفت Failover' : '+ Add Failover Pair'}
                            </Button>
                            <Button type="primary" htmlType="submit">
                              {isFa ? 'ذخیره تنظیمات' : 'Save Policy'}
                            </Button>
                          </Space>
                        </>
                      )}
                    </Form.List>
                  </Form>
                </Card>
              </Space>
            ),
          },
          {
            key: 'inspector',
            label: (
              <span>
                <ApiOutlined /> {isFa ? 'تست Outbound و Load Balancer' : 'Outbound Inspector'}
              </span>
            ),
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Card size="small" title={isFa ? 'بررسی IP خروجی و آنلاک سرویس‌ها' : 'Outbound Exit IP & Unlock Check'}>
                  <Space wrap style={{ marginBottom: 16 }}>
                    <Select
                      style={{ minWidth: 260 }}
                      value={inspectTag || undefined}
                      onChange={setInspectTag}
                      options={outboundOptions}
                      placeholder={isFa ? 'انتخاب Outbound' : 'Select Outbound'}
                    />
                    <Button type="primary" loading={inspecting} onClick={() => void runInspect()}>
                      {isFa ? 'تست خروجی و آنلاک' : 'Inspect Now'}
                    </Button>
                  </Space>
                  {inspectResult && (
                    <Card size="small" type="inner">
                      <Row gutter={[16, 8]}>
                        <Col xs={24} sm={6}><Text type="secondary">IP:</Text> <strong>{inspectResult.exitIp || 'N/A'}</strong></Col>
                        <Col xs={24} sm={6}><Text type="secondary">{isFa ? 'کشور:' : 'Country:'}</Text> <strong>{inspectResult.country} {inspectResult.countryCode ? `(${inspectResult.countryCode})` : ''}</strong></Col>
                        <Col xs={24} sm={6}><Text type="secondary">ISP:</Text> <strong>{inspectResult.isp || '-'}</strong></Col>
                        <Col xs={24} sm={6}><Text type="secondary">{isFa ? 'پینگ:' : 'Ping:'}</Text> <strong>{inspectResult.pingMs} ms</strong></Col>
                        {(inspectResult.downloadMbps || 0) > 0 && (
                          <Col xs={24} sm={6}><Text type="secondary">{isFa ? 'سرعت:' : 'Speed:'}</Text> <strong>{inspectResult.downloadMbps} Mbps</strong></Col>
                        )}
                        {(inspectResult.mtu || 0) > 0 && (
                          <Col xs={24} sm={6}><Text type="secondary">MTU:</Text> <strong>{inspectResult.mtu}</strong></Col>
                        )}
                      </Row>
                      {inspectResult.error && <Alert type="warning" showIcon message={inspectResult.error} style={{ marginTop: 12 }} />}
                      <Divider style={{ margin: '12px 0' }} />
                      <Space wrap>
                        {inspectResult.services.map((s) => (
                          <Tag
                            key={s.service}
                            color={s.status === 'unlocked' ? 'green' : s.status === 'blocked' ? 'red' : 'orange'}
                            icon={s.status === 'unlocked' ? <CheckCircleOutlined /> : undefined}
                          >
                            {s.service}: {s.status} ({s.latencyMs}ms)
                          </Tag>
                        ))}
                      </Space>
                    </Card>
                  )}
                </Card>

                <Card size="small" title={isFa ? 'ساخت سریع Load Balancer (بدون JSON)' : 'Visual Load Balancer Builder'}>
                  <Form form={balancerForm} layout="vertical" onFinish={(v) => void saveBalancer(v)}>
                    <Row gutter={12}>
                      <Col xs={24} md={6}>
                        <Form.Item name="tag" label="Tag" rules={[{ required: true }]}>
                          <Input placeholder="auto-eu" />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={8}>
                        <Form.Item name="selector" label={isFa ? 'اوتباندهای عضو' : 'Outbounds'} rules={[{ required: true }]}>
                          <Select mode="multiple" options={outboundOptions} />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={5}>
                        <Form.Item name="strategy" label={isFa ? 'استراتژی' : 'Strategy'} initialValue="leastPing">
                          <Select
                            options={[
                              { label: 'leastPing', value: 'leastPing' },
                              { label: 'leastLoad', value: 'leastLoad' },
                              { label: 'random', value: 'random' },
                              { label: 'roundRobin', value: 'roundRobin' },
                            ]}
                          />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={5}>
                        <Form.Item name="fallbackTag" label="Fallback Tag">
                          <Select allowClear options={outboundOptions} />
                        </Form.Item>
                      </Col>
                    </Row>
                    <Button type="primary" htmlType="submit">{isFa ? 'ذخیره Balancer' : 'Save Balancer'}</Button>
                  </Form>
                  <Divider style={{ margin: '12px 0' }} />
                  <Table
                    size="small"
                    rowKey="tag"
                    pagination={false}
                    dataSource={balancers}
                    columns={[
                      { title: 'Tag', dataIndex: 'tag' },
                      { title: isFa ? 'اعضا' : 'Selector', dataIndex: 'selector', render: (arr: string[]) => arr.map((x) => <Tag key={x}>{x}</Tag>) },
                      { title: isFa ? 'استراتژی' : 'Strategy', dataIndex: 'strategy' },
                      { title: 'Fallback', dataIndex: 'fallbackTag' },
                      {
                        title: isFa ? 'حذف' : 'Delete',
                        render: (_, r) => <Button danger size="small" icon={<DeleteOutlined />} onClick={() => void removeBalancer(r.tag)} />,
                      },
                    ]}
                  />
                </Card>
              </Space>
            ),
          },
          {
            key: 'abuse',
            label: (
              <span>
                <SafetyOutlined /> {isFa ? 'ضدسوءاستفاده و اتصالات زنده' : 'Anti-Abuse Guard'}
              </span>
            ),
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Card
                  size="small"
                  title={isFa ? 'تنظیمات اقدام خودکار پلکانی' : 'Stepped Anti-Abuse Policy'}
                  extra={
                    <Button size="small" type="primary" onClick={() => void runAbuseNow()}>
                      {isFa ? 'اجرای بررسی الان' : 'Run Check Now'}
                    </Button>
                  }
                >
                  <Form form={abuseForm} layout="vertical" onFinish={(v) => void saveAbuseConfig(v)}>
                    <Row gutter={12}>
                      <Col xs={12} md={4}>
                        <Form.Item name="enabled" label={isFa ? 'فعال' : 'Enabled'} valuePropName="checked"><Switch /></Form.Item>
                      </Col>
                      <Col xs={12} md={5}>
                        <Form.Item name="defaultMaxIps" label={isFa ? 'حداکثر IP مجاز' : 'Max IPs'}><InputNumber min={1} max={50} style={{ width: '100%' }} /></Form.Item>
                      </Col>
                      <Col xs={12} md={5}>
                        <Form.Item name="tempDisableMinutes" label={isFa ? 'غیرفعال‌سازی موقت (دقیقه)' : 'Temp Disable (min)'}><InputNumber min={1} max={1440} style={{ width: '100%' }} /></Form.Item>
                      </Col>
                      <Col xs={12} md={5}>
                        <Form.Item name="autoBanStrikes" label={isFa ? 'تعداد اخطار تا مسدودی' : 'Auto-Ban Strikes'}><InputNumber min={2} max={20} style={{ width: '100%' }} /></Form.Item>
                      </Col>
                      <Col xs={12} md={5}>
                        <Form.Item name="telegramAlert" label={isFa ? 'هشدار تلگرام' : 'Telegram Alert'} valuePropName="checked"><Switch /></Form.Item>
                      </Col>
                    </Row>
                    <Button type="primary" htmlType="submit">{isFa ? 'ذخیره تنظیمات' : 'Save Policy'}</Button>
                  </Form>
                </Card>

                <Card
                  size="small"
                  title={isFa ? `کاربران زنده (کل IP: ${abuse?.totalIps ?? 0} | مشکوک: ${abuse?.flaggedCount ?? 0} | مسدود: ${abuse?.bannedCount ?? 0})` : `Live Clients (IPs: ${abuse?.totalIps ?? 0} | Flagged: ${abuse?.flaggedCount ?? 0} | Banned: ${abuse?.bannedCount ?? 0})`}
                >
                  <Table
                    size="small"
                    rowKey="email"
                    dataSource={abuse?.liveClients || []}
                    columns={[
                      { title: isFa ? 'کاربر' : 'Client', dataIndex: 'email' },
                      { title: isFa ? 'تعداد IP' : 'IPs', render: (_, r) => <Tag color={r.violating ? 'red' : 'blue'}>{r.ipCount} / {r.maxIps}</Tag> },
                      { title: isFa ? 'آدرس‌ها' : 'Addresses', dataIndex: 'ips', render: (ips: string[]) => (ips || []).slice(0, 6).map((ip) => <Tag key={ip}>{ip}</Tag>) },
                      {
                        title: isFa ? 'وضعیت' : 'State',
                        dataIndex: 'state',
                        render: (st: string) => <Tag color={st === 'banned' ? 'red' : st === 'throttled' ? 'orange' : st === 'warned' ? 'gold' : 'green'}>{st}</Tag>,
                      },
                      { title: isFa ? 'اخطارها' : 'Strikes', dataIndex: 'strikes' },
                      {
                        title: isFa ? 'عملیات' : 'Action',
                        render: (_, r) =>
                          r.state !== 'ok' ? (
                            <Button size="small" type="primary" onClick={() => void unbanClient(r.email)}>
                              {isFa ? 'رفع مسدودی' : 'Unban'}
                            </Button>
                          ) : null,
                      },
                    ]}
                  />
                </Card>

                <Card size="small" title={isFa ? 'پرمصرف‌ترین کاربران' : 'Top Consumers'}>
                  <Table
                    size="small"
                    rowKey="email"
                    pagination={{ pageSize: 10 }}
                    dataSource={abuse?.topConsumers || []}
                    columns={[
                      { title: isFa ? 'کاربر' : 'Client', dataIndex: 'email' },
                      { title: isFa ? 'آپلود' : 'Up', dataIndex: 'up', render: fmtBytes },
                      { title: isFa ? 'دانلود' : 'Down', dataIndex: 'down', render: fmtBytes },
                      { title: isFa ? 'کل مصرف' : 'Total Used', dataIndex: 'totalUsed', render: fmtBytes },
                      { title: isFa ? 'وضعیت' : 'Enabled', dataIndex: 'enable', render: (v: boolean) => <Tag color={v ? 'green' : 'red'}>{v ? (isFa ? 'فعال' : 'Active') : (isFa ? 'غیرفعال' : 'Disabled')}</Tag> },
                    ]}
                  />
                </Card>
              </Space>
            ),
          },
          {
            key: 'domains',
            label: (
              <span>
                <GlobalOutlined /> {isFa ? 'مدیریت دامنه و IP تمیز' : 'Domains & Clean IPs'}
              </span>
            ),
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Card size="small" title={isFa ? 'لیست دامنه‌ها و وضعیت SSL' : 'Domain Inventory & SSL'}>
                  <Form form={newDomainForm} layout="inline" onFinish={(v) => void addDomain(v)} style={{ marginBottom: 12 }}>
                    <Form.Item name="domain" rules={[{ required: true }]}><Input placeholder="sub.example.com" /></Form.Item>
                    <Form.Item name="role" initialValue="cdn">
                      <Select style={{ width: 130 }} options={[
                        { label: 'Subscription', value: 'subscription' },
                        { label: 'CDN', value: 'cdn' },
                        { label: 'REALITY', value: 'reality' },
                      ]} />
                    </Form.Item>
                    <Form.Item name="port" initialValue={443}><InputNumber min={1} max={65535} /></Form.Item>
                    <Button type="primary" htmlType="submit">{isFa ? '+ افزودن دامنه' : '+ Add Domain'}</Button>
                  </Form>
                  <Table
                    size="small"
                    rowKey="id"
                    pagination={false}
                    dataSource={domains}
                    columns={[
                      { title: isFa ? 'دامنه' : 'Domain', dataIndex: 'domain' },
                      { title: isFa ? 'نقش' : 'Role', dataIndex: 'role', render: (r: string) => <Tag>{r}</Tag> },
                      { title: isFa ? 'پورت' : 'Port', dataIndex: 'port' },
                      {
                        title: 'SSL',
                        render: (_, r) =>
                          r.lastCheckedAt === 0 ? (
                            <Tag>{isFa ? 'بررسی نشده' : 'Unchecked'}</Tag>
                          ) : r.sslValid ? (
                            <Tag color={r.sslDaysLeft < 14 ? 'orange' : 'green'} icon={<SafetyCertificateOutlined />}>
                              {r.sslDaysLeft} {isFa ? 'روز باقی‌مانده' : 'days left'}
                            </Tag>
                          ) : (
                            <Tag color="red">{r.lastError || (isFa ? 'نامعتبر' : 'Invalid')}</Tag>
                          ),
                      },
                      {
                        title: isFa ? 'عملیات' : 'Actions',
                        render: (_, r) => (
                          <Space>
                            <Button size="small" onClick={() => void checkSSL(r.domain, r.port)}>{isFa ? 'بررسی SSL' : 'Check SSL'}</Button>
                            <Button danger size="small" icon={<DeleteOutlined />} onClick={() => void removeDomain(r.id)} />
                          </Space>
                        ),
                      },
                    ]}
                  />
                </Card>

                <Card size="small" title={isFa ? 'تعویض اضطراری دامنه با یک کلیک' : 'One-Click Emergency Domain Swap'}>
                  <Form form={swapForm} layout="inline" onFinish={(v) => void handleSwapDomain(v)}>
                    <Form.Item name="oldDomain" rules={[{ required: true }]}><Input placeholder={isFa ? 'دامنه قبلی (فیلترشده)' : 'Old domain'} /></Form.Item>
                    <Form.Item name="newDomain" rules={[{ required: true }]}><Input placeholder={isFa ? 'دامنه جدید (جایگزین)' : 'New domain'} /></Form.Item>
                    <Button type="primary" danger icon={<SwapOutlined />} htmlType="submit">
                      {isFa ? 'تعویض روی اینباندها و ساب' : 'Swap Everywhere'}
                    </Button>
                  </Form>
                </Card>

                <Card size="small" title={isFa ? 'چرخش خودکار IP تمیز Cloudflare در سابسکریپشن' : 'Cloudflare Clean IP Rotation'}>
                  <Form form={cleanIPForm} layout="vertical" onFinish={(v) => void saveCleanIPs(v)}>
                    <Row gutter={16}>
                      <Col xs={12} md={6}>
                        <Form.Item name="enabled" label={isFa ? 'فعال‌سازی چرخش IP' : 'Enable Rotation'} valuePropName="checked"><Switch /></Form.Item>
                      </Col>
                      <Col xs={12} md={6}>
                        <Form.Item name="mode" label={isFa ? 'حالت انتخاب' : 'Mode'} initialValue="round_robin">
                          <Select options={[
                            { label: isFa ? 'نوبتی (Round Robin)' : 'Round Robin', value: 'round_robin' },
                            { label: isFa ? 'تصادفی (Random)' : 'Random', value: 'random' },
                          ]} />
                        </Form.Item>
                      </Col>
                    </Row>
                    <Row gutter={16}>
                      <Col xs={24} md={12}>
                        <Form.Item name="targetDomainsText" label={isFa ? 'دامنه‌های هدف (هر خط یکی — خالی = همه VLESS/Trojan)' : 'Target Domains (one per line, empty = all)'}>
                          <Input.TextArea rows={4} placeholder="cdn.example.com" />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={12}>
                        <Form.Item name="cleanIpsText" label={isFa ? 'لیست IP تمیز (هر خط یکی)' : 'Clean IPs (one per line)'}>
                          <Input.TextArea rows={4} placeholder={'104.16.132.229\n172.64.150.10'} />
                        </Form.Item>
                      </Col>
                    </Row>
                    <Button type="primary" htmlType="submit">{isFa ? 'ذخیره IPهای تمیز' : 'Save Clean IPs'}</Button>
                  </Form>
                </Card>
              </Space>
            ),
          },
        ]}
      />
    </div>
  );
}
