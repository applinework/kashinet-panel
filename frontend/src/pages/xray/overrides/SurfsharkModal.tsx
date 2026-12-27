import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  Col,
  Divider,
  Input,
  InputNumber,
  Modal,
  Radio,
  Row,
  Select,
  Space,
  Statistic,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
} from 'antd';
import {
  CheckCircleOutlined,
  DeleteOutlined,
  GlobalOutlined,
  PlusOutlined,
  RadarChartOutlined,
  ReloadOutlined,
  SaveOutlined,
  ThunderboltOutlined,
  UploadOutlined,
} from '@ant-design/icons';

import { HttpUtil } from '@/utils';
import { countryFlag } from '../outbounds/outbounds-tab-helpers';
import './SurfsharkModal.css';

const { Text } = Typography;
const JSON_OPTS = { headers: { 'Content-Type': 'application/json' } };

interface SurfsharkModalProps {
  open: boolean;
  templateSettings: { outbounds?: SurfsharkOutboundRow[] } | null;
  onClose: () => void;
  onAddOutbound: (outbound: Record<string, unknown>) => void;
  onAddMultipleWithBalancer?: (payload: {
    outbounds: Record<string, unknown>[];
    balancerTag?: string;
    createBalancer: boolean;
  }) => void;
  onRemoveOutbound?: (tag: string) => void;
  onRefreshXrayData?: () => void;
}

interface SurfsharkOutboundRow {
  tag?: string;
  protocol?: string;
  settings?: unknown;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function getSurfsharkPeers(settings: unknown): { endpoint?: string; publicKey?: string }[] {
  if (!isRecord(settings) || !Array.isArray(settings.peers)) return [];
  return settings.peers.filter(isRecord).map((p) => ({
    endpoint: typeof p.endpoint === 'string' ? p.endpoint : undefined,
    publicKey: typeof p.publicKey === 'string' ? p.publicKey : undefined,
  }));
}

function getSurfsharkMtu(settings: unknown): number | undefined {
  if (!isRecord(settings)) return undefined;
  return typeof settings.mtu === 'number' ? settings.mtu : undefined;
}

interface SurfsharkIranServer {
  name: string;
  address: string;
}

interface SurfsharkAutoRotateConfig {
  enabled: boolean;
  intervalHours: number;
  topN: number;
  scope: 'nearby' | 'all' | 'custom';
  countryCodes?: string[];
  targetInboundId?: number;
  blockQuic: boolean;
  lastRotateAt?: number;
  lastRotateSummary?: string;
  lastRotateTags?: string[];
}

interface SurfsharkData {
  privateKey?: string;
  publicKey?: string;
  address?: string;
  dns?: string[];
  connectionMode?: 'tunneled' | 'direct' | 'hybrid';
  iranServerAddr?: string;
  iranServers?: SurfsharkIranServer[];
  resolveDirectIp?: boolean;
  autoRotate?: SurfsharkAutoRotateConfig;
  recommendedMtu?: number;
  kernelTunSupported?: boolean;
  hasKey?: boolean;
}

interface SurfsharkCluster {
  id: string;
  country: string;
  countryCode: string;
  region: string;
  location: string;
  connectionName: string;
  endpoint: string;
  pubKey: string;
  resolvedIp?: string;
  load: number;
  tags?: string[];
}

interface ServerBenchResult {
  connectionName: string;
  country: string;
  countryCode: string;
  location: string;
  pubKey: string;
  resolvedIp?: string;
  load: number;
  mtu: number;
  success: boolean;
  pingMs: number;
  iranPingMs?: number;
  jitterMs: number;
  packet4kMs: number;
  packet64kMs: number;
  fragmentationOk: boolean;
  downloadMbps: number;
  score: number;
  error?: string;
}

interface MTUBenchResult {
  mtu: number;
  success: boolean;
  pingMs: number;
  packet64kMs: number;
  fragmentationOk: boolean;
  downloadMbps: number;
  score: number;
  recommended: boolean;
  error?: string;
}

interface BenchmarkResponse {
  bestServer?: ServerBenchResult;
  recommendedMtu: number;
  connectionMode: string;
  kernelTunReady: boolean;
  serverResults: ServerBenchResult[];
  mtuResults: MTUBenchResult[];
}

interface InboundOption {
  id: number;
  tag: string;
  remark?: string;
  protocol?: string;
  port?: number;
}

function sanitizeTag(connectionName: string): string {
  const prefix = connectionName.toLowerCase().split('.')[0] || 'wg';
  return `surfshark-${prefix}`.replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '');
}

function loadColor(load: number): string {
  if (load < 35) return 'green';
  if (load < 70) return 'orange';
  return 'red';
}

function defaultMtuForMode(mode: 'tunneled' | 'direct' | 'hybrid'): number {
  if (mode === 'direct') return 1400;
  if (mode === 'hybrid') return 1340;
  return 1360;
}

export default function SurfsharkModal({
  open,
  templateSettings,
  onClose,
  onAddOutbound,
  onAddMultipleWithBalancer,
  onRemoveOutbound,
  onRefreshXrayData,
}: SurfsharkModalProps) {
  const { i18n } = useTranslation();
  const isFa = (i18n.resolvedLanguage || i18n.language || '').startsWith('fa');
  const [messageApi, messageContextHolder] = message.useMessage();
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [activeTab, setActiveTab] = useState('account');
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<SurfsharkData | null>(null);
  const [keyInput, setKeyInput] = useState('');
  const [mode, setMode] = useState<'tunneled' | 'direct' | 'hybrid'>('tunneled');
  const [mtu, setMtu] = useState<number>(1360);
  const [keepAlive, setKeepAlive] = useState<number>(25);
  const [useKernelTun, setUseKernelTun] = useState<boolean>(true);
  const [resolveDirectIp, setResolveDirectIp] = useState<boolean>(false);
  const [addingSelected, setAddingSelected] = useState<boolean>(false);

  const [clusters, setClusters] = useState<SurfsharkCluster[]>([]);
  const [clustersLoading, setClustersLoading] = useState(false);
  const [search, setSearch] = useState('');
  const [selectedNames, setSelectedNames] = useState<string[]>([]);

  const [benchCountries, setBenchCountries] = useState<string[]>(['TR', 'BG', 'DE', 'NL']);
  const [iranServerAddr, setIranServerAddr] = useState<string>('');
  const [scanAllCountries, setScanAllCountries] = useState<boolean>(false);
  const [balancerTopN, setBalancerTopN] = useState<number>(8);
  const [benchLoading, setBenchLoading] = useState(false);
  const [benchResult, setBenchResult] = useState<BenchmarkResponse | null>(null);

  const [inbounds, setInbounds] = useState<InboundOption[]>([]);
  const [perUserMode, setPerUserMode] = useState<'clean_single' | 'single_port' | 'clone' | 'bind'>('clean_single');
  const [baseInboundId, setBaseInboundId] = useState<number | undefined>(undefined);
  const [selectedOutTags, setSelectedOutTags] = useState<string[]>([]);
  const [balancerRemark, setBalancerRemark] = useState('Smart Auto-Best (Surfshark)');
  const [appAwareObs, setAppAwareObs] = useState(true);
  const [blockQuic, setBlockQuic] = useState(true);
  const [hideRawCountries, setHideRawCountries] = useState(false);
  const [perUserLoading, setPerUserLoading] = useState(false);

  const [iranServers, setIranServers] = useState<SurfsharkIranServer[]>([]);
  const [newIranName, setNewIranName] = useState('');
  const [newIranAddr, setNewIranAddr] = useState('');
  const [iranSaving, setIranSaving] = useState(false);

  const [autoRotate, setAutoRotate] = useState<SurfsharkAutoRotateConfig>({
    enabled: false,
    intervalHours: 6,
    topN: 3,
    scope: 'nearby',
    blockQuic: true,
  });
  const [rotateSaving, setRotateSaving] = useState(false);
  const [rotateRunning, setRotateRunning] = useState(false);

  const existingSurfshark = useMemo(() => {
    return (templateSettings?.outbounds ?? []).filter(
      (o) =>
        o.protocol === 'wireguard' &&
        ((o.tag ?? '').toLowerCase().includes('surfshark') ||
          getSurfsharkPeers(o.settings).some((p) => (p.endpoint ?? '').includes('surfshark.com'))),
    );
  }, [templateSettings?.outbounds]);

  const loadAccount = useCallback(async () => {
    const res = await HttpUtil.post('/panel/api/xray/surfshark/data', {});
    if (res?.success && res.obj) {
      const d = res.obj as SurfsharkData;
      setData(d);
      const nextMode = d.connectionMode || 'tunneled';
      setMode(nextMode);
      setMtu(d.recommendedMtu || defaultMtuForMode(nextMode));
      if (d.iranServerAddr) {
        setIranServerAddr(d.iranServerAddr);
      }
      if (Array.isArray(d.iranServers)) {
        setIranServers(d.iranServers);
      }
      setResolveDirectIp(Boolean(d.resolveDirectIp));
      if (d.autoRotate) {
        setAutoRotate({
          enabled: Boolean(d.autoRotate.enabled),
          intervalHours: d.autoRotate.intervalHours || 3,
          topN: d.autoRotate.topN || 6,
          scope: d.autoRotate.scope || 'nearby',
          countryCodes: d.autoRotate.countryCodes,
          targetInboundId: d.autoRotate.targetInboundId,
          blockQuic: d.autoRotate.blockQuic !== false,
          lastRotateAt: d.autoRotate.lastRotateAt,
          lastRotateSummary: d.autoRotate.lastRotateSummary,
          lastRotateTags: d.autoRotate.lastRotateTags,
        });
      }
      if (d.kernelTunSupported === false) {
        setUseKernelTun(false);
      }
    }
  }, []);

  const loadClusters = useCallback(
    async (force = false) => {
      setClustersLoading(true);
      try {
        const res = await HttpUtil.post(
          `/panel/api/xray/surfshark/clusters${force ? '?force=true' : ''}`,
          {},
        );
        if (res?.success && Array.isArray(res.obj)) {
          setClusters(res.obj as SurfsharkCluster[]);
        } else if (res?.msg) {
          messageApi.error(res.msg);
        }
      } finally {
        setClustersLoading(false);
      }
    },
    [messageApi],
  );

  const loadInbounds = useCallback(async () => {
    const res = await HttpUtil.get('/panel/api/inbounds/options');
    if (res?.success && Array.isArray(res.obj)) {
      setInbounds(res.obj as InboundOption[]);
    }
  }, []);

  useEffect(() => {
    if (!open) return;
    void loadAccount();
    void loadClusters(false);
    void loadInbounds();
  }, [open, loadAccount, loadClusters, loadInbounds]);

  const handleSaveKey = async () => {
    if (!keyInput.trim() && !data?.hasKey) {
      messageApi.warning(
        isFa ? 'لطفاً PrivateKey یا فایل .conf را وارد کنید' : 'Enter PrivateKey or .conf content',
      );
      return;
    }
    setLoading(true);
    try {
      const payload = {
        key: keyInput.trim() || data?.privateKey || '',
        connectionMode: mode,
        resolveDirectIp,
      };
      const res = await HttpUtil.post('/panel/api/xray/surfshark/setKey', payload, JSON_OPTS);
      if (res?.success && res.obj) {
        const saved = res.obj as SurfsharkData;
        setData(saved);
        setMtu(saved.recommendedMtu || defaultMtuForMode(mode));
        setKeyInput('');
        messageApi.success(
          isFa ? 'اطلاعات سورف‌شارک ذخیره شد' : 'Surfshark credentials saved successfully',
        );
      } else {
        messageApi.error(res?.msg || 'Failed to save key');
      }
    } finally {
      setLoading(false);
    }
  };

  const handleDeleteKey = async () => {
    setLoading(true);
    try {
      const res = await HttpUtil.post('/panel/api/xray/surfshark/del', {});
      if (res?.success) {
        setData(null);
        messageApi.success(isFa ? 'کلید حذف شد' : 'Surfshark key cleared');
      }
    } finally {
      setLoading(false);
    }
  };

  const handleConfUpload = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const text = typeof reader.result === 'string' ? reader.result : '';
      if (text) {
        setKeyInput(text);
        messageApi.info(isFa ? 'فایل .conf خوانده شد؛ ذخیره را بزنید' : '.conf loaded — click Save');
      }
    };
    reader.readAsText(file);
    e.target.value = '';
  };

  const handleToggleResolveDirectIp = async (next: boolean) => {
    setResolveDirectIp(next);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/setResolveIp',
        { resolveDirectIp: next },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        setData(res.obj as SurfsharkData);
        messageApi.success(
          next
            ? isFa
              ? 'حالت سرور ایران (تبدیل خودکار دامنه به IP تمیز با DoH) فعال شد'
              : 'Iran Server Mode (DoH clean IPv4 resolution) enabled'
            : isFa
              ? 'حالت آی‌پی مستقیم DoH غیرفعال شد'
              : 'Iran DoH Direct-IP mode disabled',
        );
      } else if (res?.msg) {
        messageApi.error(res.msg);
      }
    } catch {
      messageApi.error(isFa ? 'خطا در ذخیره تنظیم DoH' : 'Failed to save DoH setting');
    }
  };

  const buildOutbound = (
    cluster: SurfsharkCluster,
    mtuOverride?: number,
    resolvedIpOverride?: string,
  ) => ({
    tag: sanitizeTag(cluster.connectionName),
    protocol: 'wireguard',
    targetStrategy: 'ForceIPv4',
    streamSettings: {
      sockopt: {
        domainStrategy: 'UseIPv4',
      },
    },
    settings: {
      secretKey: data?.privateKey || '',
      address: [data?.address || '10.14.0.2/32'],
      mtu: mtuOverride ?? mtu,
      noKernelTun: !(useKernelTun && data?.kernelTunSupported !== false),
      peers: [
        {
          endpoint: `${resolvedIpOverride || cluster.resolvedIp || cluster.connectionName}:51820`,
          publicKey: cluster.pubKey,
          allowedIPs: ['0.0.0.0/0'],
          keepAlive,
        },
      ],
    },
  });

  const handleAddSelected = async (createBalancer: boolean) => {
    if (!data?.hasKey || !data.privateKey) {
      messageApi.warning(
        isFa ? 'ابتدا در تب اول کلید سورف‌شارک را ذخیره کنید' : 'Save your Surfshark key first',
      );
      setActiveTab('account');
      return;
    }
    const chosen = clusters.filter((c) => selectedNames.includes(c.connectionName));
    if (chosen.length === 0) {
      messageApi.warning(isFa ? 'حداقل یک سرور انتخاب کنید' : 'Select at least one server');
      return;
    }
    let ipMap: Record<string, string> = {};
    if (resolveDirectIp) {
      setAddingSelected(true);
      try {
        const res = await HttpUtil.post(
          '/panel/api/xray/surfshark/resolveIps',
          { connectionNames: chosen.map((c) => c.connectionName) },
          JSON_OPTS,
        );
        if (res?.success && res.obj && typeof res.obj === 'object') {
          ipMap = res.obj as Record<string, string>;
        }
        const unresolved = chosen.filter((c) => !ipMap[c.connectionName]).length;
        if (unresolved > 0) {
          messageApi.warning(
            isFa
              ? `آی‌پی تمیز برای ${unresolved} سرور پیدا نشد و با دامنه ثبت می‌شوند`
              : `${unresolved} server(s) could not be resolved via DoH and kept hostname`,
          );
        }
      } finally {
        setAddingSelected(false);
      }
    }
    const obs = chosen.map((c) => buildOutbound(c, undefined, ipMap[c.connectionName]));
    if (onAddMultipleWithBalancer) {
      onAddMultipleWithBalancer({
        outbounds: obs,
        balancerTag: 'surfshark-auto',
        createBalancer: createBalancer && obs.length > 1,
      });
    } else {
      obs.forEach((ob) => onAddOutbound(ob));
    }
    messageApi.success(
      createBalancer && obs.length > 1
        ? isFa
          ? `${obs.length} سرور + بالانسر خودکار (leastPing) اضافه شد`
          : `Added ${obs.length} servers + leastPing balancer`
        : isFa
          ? `${obs.length} اوت‌باند اضافه شد`
          : `Added ${obs.length} outbounds`,
    );
    setSelectedNames([]);
  };

  const handleRunBenchmark = async () => {
    if (!data?.hasKey) {
      messageApi.warning(
        isFa ? 'ابتدا در تب اول کلید سورف‌شارک را ذخیره کنید' : 'Save your Surfshark key first',
      );
      setActiveTab('account');
      return;
    }
    setBenchLoading(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/benchmark',
        {
          countryCodes: scanAllCountries ? [] : benchCountries,
          scanAllCountries,
          iranServerAddr: iranServerAddr.trim(),
          maxServers: scanAllCountries ? 120 : Math.max(8, balancerTopN),
          connectionMode: mode,
          resolveDirectIp,
        },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const br = res.obj as BenchmarkResponse;
        setBenchResult(br);
        if (br.recommendedMtu >= 1200) {
          setMtu(br.recommendedMtu);
        }
        messageApi.success(
          isFa
            ? `بنچمارک کامل شد — بهترین MTU: ${br.recommendedMtu}`
            : `Benchmark complete — Best MTU: ${br.recommendedMtu}`,
        );
      } else {
        messageApi.error(res?.msg || 'Benchmark failed');
      }
    } finally {
      setBenchLoading(false);
    }
  };

  const handleApplyTopNFromBench = () => {
    if (!benchResult || !data?.privateKey) return;
    const count = Math.max(1, Math.min(balancerTopN, 50));
    const top = benchResult.serverResults.filter((s) => s.success).slice(0, count);
    if (top.length === 0) return;
    const obs = top.map((s) => ({
      tag: sanitizeTag(s.connectionName),
      protocol: 'wireguard',
      targetStrategy: 'ForceIPv4',
      streamSettings: {
        sockopt: {
          domainStrategy: 'UseIPv4',
        },
      },
      settings: {
        secretKey: data.privateKey || '',
        address: [data.address || '10.14.0.2/32'],
        mtu: benchResult.recommendedMtu || mtu,
        noKernelTun: !(useKernelTun && data.kernelTunSupported !== false),
        peers: [
          {
            endpoint: `${resolveDirectIp && s.resolvedIp ? s.resolvedIp : s.connectionName}:51820`,
            publicKey: s.pubKey,
            allowedIPs: ['0.0.0.0/0'],
            keepAlive,
          },
        ],
      },
    }));
    if (onAddMultipleWithBalancer) {
      onAddMultipleWithBalancer({
        outbounds: obs,
        balancerTag: 'surfshark-auto',
        createBalancer: obs.length > 1,
      });
    } else {
      obs.forEach((ob) => onAddOutbound(ob));
    }
    messageApi.success(
      isFa
        ? `${obs.length} سرور برتر با MTU ${benchResult.recommendedMtu} و بالانسر هوشمند اضافه شدند`
        : `Applied top ${obs.length} servers with MTU ${benchResult.recommendedMtu}`,
    );
  };

  const handleSelectAllUniqueCountries = () => {
    const seen = new Set<string>();
    const names: string[] = [];
    for (const c of clusters) {
      if (!c.countryCode || seen.has(c.countryCode)) continue;
      seen.add(c.countryCode);
      names.push(c.connectionName);
    }
    setSelectedNames(names);
    messageApi.info(
      isFa
        ? `${names.length} کشور (خلوت‌ترین سرور هر کشور) انتخاب شد`
        : `Selected best server from all ${names.length} countries`,
    );
  };

  const handleSelectNearby10 = () => {
    const nearby = ['TR', 'AE', 'BG', 'DE', 'NL', 'FI', 'AT', 'FR', 'GB', 'SE'];
    const seen = new Set<string>();
    const names: string[] = [];
    for (const c of clusters) {
      if (nearby.includes(c.countryCode) && !seen.has(c.countryCode)) {
        seen.add(c.countryCode);
        names.push(c.connectionName);
      }
    }
    setSelectedNames(names);
  };

  const handleSaveIranServers = async (nextList?: SurfsharkIranServer[]) => {
    const list = nextList ?? iranServers;
    setIranSaving(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/saveIranServers',
        { iranServers: list },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const d = res.obj as SurfsharkData;
        setIranServers(d.iranServers ?? list);
        if (d.iranServerAddr !== undefined) setIranServerAddr(d.iranServerAddr);
        messageApi.success(isFa ? 'لیست سرورهای ایران ذخیره شد' : 'Iran servers saved');
      } else {
        messageApi.error(res?.msg || 'Failed to save Iran servers');
      }
    } finally {
      setIranSaving(false);
    }
  };

  const handleSaveAutoRotate = async () => {
    setRotateSaving(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/saveAutoRotate',
        autoRotate,
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const d = res.obj as SurfsharkData;
        if (d.autoRotate) setAutoRotate(d.autoRotate);
        messageApi.success(
          isFa ? 'تنظیمات اتوپایلوت و چرخش خودکار ذخیره شد' : 'Autopilot schedule saved',
        );
      } else {
        messageApi.error(res?.msg || 'Failed to save autopilot settings');
      }
    } finally {
      setRotateSaving(false);
    }
  };

  const handleRotateNow = async () => {
    setRotateRunning(true);
    try {
      const res = await HttpUtil.post('/panel/api/xray/surfshark/rotateNow', {}, JSON_OPTS);
      if (res?.success && res.obj) {
        const ar = res.obj as SurfsharkAutoRotateConfig;
        setAutoRotate(ar);
        messageApi.success(ar.lastRotateSummary || (isFa ? 'چرخش خودکار انجام شد' : 'Rotated'));
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Auto-rotate failed');
      }
    } finally {
      setRotateRunning(false);
    }
  };

  const handleSetupPerUser = async () => {
    if ((perUserMode === 'clean_single' || perUserMode === 'single_port' || perUserMode === 'clone') && !baseInboundId) {
      messageApi.warning(
        isFa ? 'یک Inbound پایه انتخاب کنید' : 'Select a base inbound first',
      );
      return;
    }
    if (selectedOutTags.length === 0) {
      messageApi.warning(
        isFa ? 'حداقل یک اوت‌باند کشور انتخاب کنید' : 'Select at least one country outbound',
      );
      return;
    }
    setPerUserLoading(true);
    try {
      const countries = selectedOutTags.map((tag) => {
        const short = tag.replace(/^surfshark-/i, '').toUpperCase();
        const cc = (short.split('-')[0] || short).toUpperCase();
        return { outboundTag: tag, countryCode: cc, country: short || tag };
      });
      const outboundsToPersist = existingSurfshark.filter(
        (o) => typeof o.tag === 'string' && selectedOutTags.includes(o.tag),
      );
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/perUserSetup',
        {
          mode: perUserMode,
          baseInboundId: baseInboundId || 0,
          countries,
          outbounds: outboundsToPersist,
          createSubBalancer: perUserMode !== 'clean_single',
          balancerRemark,
          appAwareObservatory: appAwareObs,
          blockQuic,
          hideCountriesInRawSub: hideRawCountries,
        },
        JSON_OPTS,
      );
      if (res?.success) {
        messageApi.success(
          isFa
            ? 'مسیریابی هوشمند به تفکیک کاربر + SubBalancer ساخته شد'
            : 'Per-user smart routing and leastPing SubBalancer created',
        );
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Setup failed');
      }
    } finally {
      setPerUserLoading(false);
    }
  };

  const filteredClusters = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return clusters;
    return clusters.filter(
      (c) =>
        c.country.toLowerCase().includes(q) ||
        c.countryCode.toLowerCase().includes(q) ||
        c.location.toLowerCase().includes(q) ||
        c.connectionName.toLowerCase().includes(q),
    );
  }, [clusters, search]);

  const countryOptions = useMemo(() => {
    const seen = new Map<string, string>();
    for (const c of clusters) {
      if (!seen.has(c.countryCode)) {
        seen.set(c.countryCode, c.country);
      }
    }
    return [...seen.entries()].map(([code, name]) => ({
      value: code,
      label: `${countryFlag(code)} ${name} (${code})`,
    }));
  }, [clusters]);

  return (
    <Modal
      open={open}
      onCancel={onClose}
      footer={null}
      width={920}
      className="surfshark-modal"
      title={
        <Space>
          <GlobalOutlined />
          <span>{isFa ? 'سورف‌شارک پرو — اوت‌باند پرسرعت، بنچمارک پکت و مسیریابی هوشمند' : 'Surfshark Pro — High-Speed WireGuard & Packet Benchmark'}</span>
        </Space>
      }
    >
      {messageContextHolder}
      <div className="surfshark-status-bar">
        <Space wrap>
          <Tag color={data?.hasKey ? 'green' : 'default'}>
            {data?.hasKey
              ? isFa
                ? 'کلید فعال'
                : 'Key Active'
              : isFa
                ? 'کلید ثبت نشده'
                : 'No Key'}
          </Tag>
          <Tag color={data?.kernelTunSupported !== false ? 'blue' : 'orange'}>
            {data?.kernelTunSupported !== false
              ? isFa
                ? 'شتاب‌دهنده Kernel TUN آماده'
                : 'Kernel TUN Ready'
              : isFa
                ? 'حالت Userspace'
                : 'Userspace Fallback'}
          </Tag>
          <Tag color="purple">MTU: {mtu}</Tag>
          <Tag color="cyan">
            {mode === 'tunneled'
              ? isFa
                ? 'تانل ایران (nginx-pro)'
                : 'Iran Tunneled'
              : mode === 'direct'
                ? isFa
                  ? 'مستقیم خارج'
                  : 'Direct Foreign'
                : isFa
                  ? 'ترکیبی (هیبرید)'
                  : 'Hybrid'}
          </Tag>
          {resolveDirectIp && (
            <Tag color="gold">
              {isFa ? 'حالت ایران: آی‌پی مستقیم DoH' : 'Iran DoH Direct IP'}
            </Tag>
          )}
        </Space>
        <Text type="secondary">
          {isFa ? `تعداد کلاسترهای زنده: ${clusters.length}` : `Live clusters: ${clusters.length}`}
        </Text>
      </div>

      <Tabs
        activeKey={activeTab}
        onChange={setActiveTab}
        items={[
          {
            key: 'account',
            label: isFa ? '۱. کلید و پروفایل شبکه' : '1. Account & Mode',
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Alert
                  type="info"
                  showIcon
                  message={
                    isFa
                      ? 'کلید خصوصی WireGuard سورف‌شارک یا فایل .conf را وارد کنید. این کلید برای تمام ۱۴۲ سرور دنیا کار می‌کند.'
                      : 'Paste your Surfshark WireGuard PrivateKey or upload a .conf file. One key works across all 142 live clusters.'
                  }
                />
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".conf,.txt"
                  style={{ display: 'none' }}
                  onChange={handleConfUpload}
                />
                <Input.TextArea
                  rows={4}
                  value={keyInput}
                  onChange={(e) => setKeyInput(e.target.value)}
                  placeholder={
                    data?.hasKey
                      ? isFa
                        ? 'کلید قبلی ذخیره شده است. برای تغییر، کلید یا .conf جدید وارد کنید...'
                        : 'Key already saved. Paste a new PrivateKey or .conf to replace...'
                      : 'PrivateKey=...  (or full [Interface] .conf)'
                  }
                />
                <Space wrap>
                  <Button icon={<UploadOutlined />} onClick={() => fileInputRef.current?.click()}>
                    {isFa ? 'آپلود فایل .conf' : 'Upload .conf'}
                  </Button>
                  <Button
                    type="primary"
                    icon={<SaveOutlined />}
                    loading={loading}
                    onClick={() => void handleSaveKey()}
                  >
                    {isFa ? 'ذخیره کلید و پروفایل' : 'Save Key & Profile'}
                  </Button>
                  {data?.hasKey && (
                    <Button danger icon={<DeleteOutlined />} onClick={() => void handleDeleteKey()}>
                      {isFa ? 'حذف کلید' : 'Clear Key'}
                    </Button>
                  )}
                </Space>

                <Divider style={{ margin: '8px 0' }} />

                <div>
                  <Text strong style={{ display: 'block', marginBottom: 6 }}>
                    {isFa ? 'حالت اتصال سرور:' : 'Server Network Profile:'}
                  </Text>
                  <Radio.Group
                    value={mode}
                    onChange={(e) => {
                      const next = e.target.value as 'tunneled' | 'direct' | 'hybrid';
                      setMode(next);
                      setMtu(defaultMtuForMode(next));
                    }}
                  >
                    <Radio.Button value="tunneled">
                      {isFa ? 'تانل ایران / nginx-pro (MTU 1320)' : 'Iran Tunneled (MTU 1320)'}
                    </Radio.Button>
                    <Radio.Button value="hybrid">
                      {isFa ? 'ترکیبی مستقیم + تانل (MTU 1340)' : 'Hybrid (MTU 1340)'}
                    </Radio.Button>
                    <Radio.Button value="direct">
                      {isFa ? 'مستقیم خارج بدون تانل (MTU 1400)' : 'Direct Foreign (MTU 1400)'}
                    </Radio.Button>
                  </Radio.Group>
                </div>

                <Row gutter={16}>
                  <Col xs={24} sm={8}>
                    <Text type="secondary">MTU:</Text>{' '}
                    <InputNumber min={1200} max={1500} value={mtu} onChange={(v) => setMtu(v || 1320)} />
                  </Col>
                  <Col xs={24} sm={8}>
                    <Text type="secondary">KeepAlive (s):</Text>{' '}
                    <InputNumber
                      min={0}
                      max={120}
                      value={keepAlive}
                      onChange={(v) => setKeepAlive(v ?? 25)}
                    />
                  </Col>
                  <Col xs={24} sm={8}>
                    <Space>
                      <Text type="secondary">{isFa ? 'Kernel TUN:' : 'Kernel TUN:'}</Text>
                      <Switch
                        checked={useKernelTun}
                        disabled={data?.kernelTunSupported === false}
                        onChange={setUseKernelTun}
                      />
                    </Space>
                  </Col>
                </Row>

                <div
                  style={{
                    padding: '10px 12px',
                    borderRadius: 8,
                    border: '1px solid rgba(250, 173, 20, 0.35)',
                    background: 'rgba(250, 173, 20, 0.06)',
                  }}
                >
                  <Space align="start">
                    <Switch
                      checked={resolveDirectIp}
                      onChange={(v) => void handleToggleResolveDirectIp(v)}
                    />
                    <div>
                      <Text strong>
                        {isFa
                          ? 'حالت سرور ایران (تبدیل خودکار دامنه سورف‌شارک به IP تمیز با DoH رمزنگاری‌شده)'
                          : 'Iran Server Mode (Auto-Resolve Clean IPv4 via Encrypted DoH)'}
                      </Text>
                      <br />
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {isFa
                          ? 'در سرورهای ایران که DNS دامنه *.surfshark.com مسموم می‌شود، آی‌پی واقعی از طریق DoH (AdGuard / Cloudflare / Google) گرفته شده و مستقیم داخل کانفیگ قرار می‌گیرد.'
                          : 'Bypasses poisoned OS port-53 DNS on Iran servers by resolving clean IPv4 via direct-IP HTTPS DoH (AdGuard / Cloudflare / Google).'}
                      </Text>
                    </div>
                  </Space>
                </div>
              </Space>
            ),
          },
          {
            key: 'servers',
            label: isFa ? '۲. کشورها و ساخت بالانسر' : '2. Servers & Balancer',
            children: (
              <>
                <div className="surfshark-section-actions">
                  <Space wrap>
                    <Input.Search
                      allowClear
                      placeholder={isFa ? 'جستجو کشور، شهر یا هاست...' : 'Search country, city...'}
                      value={search}
                      onChange={(e) => setSearch(e.target.value)}
                      style={{ width: 220 }}
                    />
                    <Button
                      icon={<ReloadOutlined />}
                      loading={clustersLoading}
                      onClick={() => void loadClusters(true)}
                    >
                      {isFa ? 'بروزرسانی لیست' : 'Refresh'}
                    </Button>
                    <Button onClick={handleSelectNearby10}>
                      {isFa ? '۱۰ کشور نزدیک ایران' : 'Top 10 Nearby'}
                    </Button>
                    <Button onClick={handleSelectAllUniqueCountries}>
                      {isFa ? 'همه کشورها (۱ از هر کشور)' : 'All Countries'}
                    </Button>
                    {selectedNames.length > 0 && (
                      <Button danger type="link" onClick={() => setSelectedNames([])}>
                        {isFa ? 'پاک کردن انتخاب' : 'Clear'}
                      </Button>
                    )}
                  </Space>
                  <Space wrap>
                    <Button
                      icon={<PlusOutlined />}
                      loading={addingSelected}
                      disabled={selectedNames.length === 0}
                      onClick={() => void handleAddSelected(false)}
                    >
                      {isFa
                        ? `افزودن ${selectedNames.length} کشور مجزا`
                        : `Add ${selectedNames.length} Selected`}
                    </Button>
                    <Button
                      type="primary"
                      icon={<ThunderboltOutlined />}
                      loading={addingSelected}
                      disabled={selectedNames.length < 2}
                      onClick={() => void handleAddSelected(true)}
                    >
                      {isFa ? 'افزودن + بالانسر خودکار' : 'Add + Auto Balancer'}
                    </Button>
                  </Space>
                </div>

                <Table<SurfsharkCluster>
                  size="small"
                  rowKey="connectionName"
                  loading={clustersLoading}
                  dataSource={filteredClusters}
                  pagination={{ pageSize: 8, showSizeChanger: false }}
                  rowSelection={{
                    selectedRowKeys: selectedNames,
                    onChange: (keys) => setSelectedNames(keys as string[]),
                  }}
                  columns={[
                    {
                      title: isFa ? 'کشور' : 'Country',
                      dataIndex: 'country',
                      render: (_: string, row: SurfsharkCluster) => (
                        <span>
                          {countryFlag(row.countryCode)} <strong>{row.country}</strong> ({row.countryCode})
                        </span>
                      ),
                    },
                    { title: isFa ? 'شهر' : 'City', dataIndex: 'location' },
                    { title: isFa ? 'هاست' : 'Host', dataIndex: 'connectionName' },
                    {
                      title: isFa ? 'شلوغی' : 'Load',
                      dataIndex: 'load',
                      sorter: (a, b) => a.load - b.load,
                      render: (load: number) => <Tag color={loadColor(load)}>{load}%</Tag>,
                    },
                  ]}
                />

                {existingSurfshark.length > 0 && (
                  <Card
                    size="small"
                    style={{ marginTop: 12 }}
                    title={isFa ? 'اوت‌باندهای فعلی سورف‌شارک' : 'Active Surfshark Outbounds'}
                  >
                    <Space wrap>
                      {existingSurfshark.map((ob) => (
                        <Tag
                          key={ob.tag}
                          closable={Boolean(onRemoveOutbound && ob.tag)}
                          onClose={() => ob.tag && onRemoveOutbound?.(ob.tag)}
                        >
                          {ob.tag} {getSurfsharkMtu(ob.settings) ? `(MTU ${getSurfsharkMtu(ob.settings)})` : ''}
                        </Tag>
                      ))}
                    </Space>
                  </Card>
                )}
              </>
            ),
          },
          {
            key: 'benchmark',
            label: isFa ? '۳. بنچمارک پکت و MTU' : '3. Packet & MTU Lab',
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Row gutter={[12, 10]} align="middle">
                  <Col xs={24} md={12}>
                    <Input
                      allowClear
                      value={iranServerAddr}
                      onChange={(e) => setIranServerAddr(e.target.value)}
                      addonBefore={isFa ? 'آی‌پی سرور ایران' : 'Iran Server IP'}
                      placeholder="185.x.x.x or 185.x.x.x:443"
                    />
                  </Col>
                  <Col xs={24} md={12}>
                    <Space wrap>
                      <Text type="secondary">{isFa ? 'تست همه کشورها:' : 'Scan ALL Countries:'}</Text>
                      <Switch checked={scanAllCountries} onChange={setScanAllCountries} />
                      <Text type="secondary">{isFa ? 'تعداد در بالانسر:' : 'Balancer Top N:'}</Text>
                      <InputNumber
                        min={2}
                        max={50}
                        value={balancerTopN}
                        onChange={(v) => setBalancerTopN(v || 8)}
                        style={{ width: 70 }}
                      />
                    </Space>
                  </Col>
                </Row>

                <div className="surfshark-section-actions">
                  {!scanAllCountries && (
                    <Select
                      mode="multiple"
                      allowClear
                      style={{ minWidth: 260, maxWidth: 460 }}
                      placeholder={
                        isFa ? 'انتخاب کشورها برای تست (اختیاری)' : 'Countries to benchmark (optional)'
                      }
                      value={benchCountries}
                      options={countryOptions}
                      onChange={setBenchCountries}
                    />
                  )}
                  <Space wrap>
                    <Button
                      type="primary"
                      icon={<RadarChartOutlined />}
                      loading={benchLoading}
                      onClick={() => void handleRunBenchmark()}
                    >
                      {scanAllCountries
                        ? isFa
                          ? 'تست همه کشورها + پینگ ایران'
                          : 'Scan ALL Countries + Iran Ping'
                        : isFa
                          ? 'شروع تست جامع سرعت و پینگ ایران'
                          : 'Run Full Packet, Iran & MTU Benchmark'}
                    </Button>
                    {benchResult?.serverResults?.some((s) => s.success) && (
                      <Button icon={<CheckCircleOutlined />} onClick={handleApplyTopNFromBench}>
                        {isFa
                          ? `اعمال ${balancerTopN} سرور برتر + بالانسر`
                          : `Apply Top ${balancerTopN} + Balancer`}
                      </Button>
                    )}
                  </Space>
                </div>

                {benchResult && (
                  <>
                    <Row gutter={12} className="surfshark-summary-grid">
                      <Col xs={12} sm={6}>
                        <Card size="small">
                          <Statistic
                            title={isFa ? 'بهترین سرور' : 'Best Server'}
                            value={benchResult.bestServer?.countryCode || '-'}
                            suffix={benchResult.bestServer?.location || ''}
                          />
                        </Card>
                      </Col>
                      <Col xs={12} sm={6}>
                        <Card size="small">
                          <Statistic
                            title={isFa ? 'سرعت دانلود واقعی' : 'Download'}
                            value={benchResult.bestServer?.downloadMbps || 0}
                            suffix="Mbps"
                          />
                        </Card>
                      </Col>
                      <Col xs={12} sm={6}>
                        <Card size="small">
                          <Statistic
                            title={isFa ? 'بهترین MTU' : 'Best MTU'}
                            value={benchResult.recommendedMtu}
                          />
                        </Card>
                      </Col>
                      <Col xs={12} sm={6}>
                        <Card size="small">
                          <Statistic
                            title={isFa ? 'پینگ 64B' : 'Ping (64B)'}
                            value={benchResult.bestServer?.pingMs || 0}
                            suffix="ms"
                          />
                        </Card>
                      </Col>
                    </Row>

                    <Table<ServerBenchResult>
                      size="small"
                      rowKey="connectionName"
                      pagination={false}
                      dataSource={benchResult.serverResults}
                      columns={[
                        {
                          title: isFa ? 'سرور' : 'Server',
                          render: (_: unknown, r: ServerBenchResult) =>
                            `${countryFlag(r.countryCode)} ${r.country} - ${r.location}`,
                        },
                        {
                          title: isFa ? 'پینگ ایران' : 'Iran Ping',
                          dataIndex: 'iranPingMs',
                          sorter: (a, b) => (a.iranPingMs || 99999) - (b.iranPingMs || 99999),
                          render: (v?: number) =>
                            v && v > 0 ? (
                              <Tag color={v < 120 ? 'green' : v < 250 ? 'orange' : 'red'}>{v} ms</Tag>
                            ) : (
                              <Text type="secondary">-</Text>
                            ),
                        },
                        { title: '64B Ping', dataIndex: 'pingMs', render: (v: number) => `${v} ms` },
                        { title: 'Jitter', dataIndex: 'jitterMs', render: (v: number) => `${v} ms` },
                        { title: '4KB', dataIndex: 'packet4kMs', render: (v: number) => (v ? `${v} ms` : '-') },
                        {
                          title: '64KB',
                          dataIndex: 'fragmentationOk',
                          render: (ok: boolean, r: ServerBenchResult) => (
                            <Tag color={ok ? 'green' : 'red'}>
                              {ok ? `${r.packet64kMs} ms` : isFa ? 'قطعه قطعه' : 'Fail'}
                            </Tag>
                          ),
                        },
                        {
                          title: 'Mbps',
                          dataIndex: 'downloadMbps',
                          render: (v: number) => <strong>{v} Mbps</strong>,
                        },
                        {
                          title: isFa ? 'امتیاز' : 'Score',
                          dataIndex: 'score',
                          render: (v: number) => <Tag color={v >= 70 ? 'green' : 'orange'}>{v}</Tag>,
                        },
                      ]}
                    />

                    {benchResult.mtuResults.length > 0 && (
                      <Table<MTUBenchResult>
                        size="small"
                        rowKey="mtu"
                        pagination={false}
                        dataSource={benchResult.mtuResults}
                        columns={[
                          {
                            title: 'MTU',
                            dataIndex: 'mtu',
                            render: (v: number, r: MTUBenchResult) => (
                              <Space>
                                <strong>{v}</strong>
                                {r.recommended && (
                                  <Tag color="green">{isFa ? 'پیشنهادی' : 'Best'}</Tag>
                                )}
                              </Space>
                            ),
                          },
                          { title: 'Ping', dataIndex: 'pingMs', render: (v: number) => `${v} ms` },
                          {
                            title: '64KB',
                            dataIndex: 'fragmentationOk',
                            render: (ok: boolean) => (
                              <Tag color={ok ? 'green' : 'red'}>{ok ? 'OK' : 'Frag'}</Tag>
                            ),
                          },
                          {
                            title: 'Mbps',
                            dataIndex: 'downloadMbps',
                            render: (v: number) => `${v} Mbps`,
                          },
                          {
                            title: '',
                            render: (_: unknown, r: MTUBenchResult) => (
                              <Button size="small" onClick={() => setMtu(r.mtu)}>
                                {isFa ? 'استفاده از این MTU' : 'Use MTU'}
                              </Button>
                            ),
                          },
                        ]}
                      />
                    )}
                  </>
                )}
              </Space>
            ),
          },
          {
            key: 'per-user',
            label: isFa ? '۴. انتخاب هوشمند هر کاربر' : '4. Per-User Smart Route',
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Alert
                  type="success"
                  showIcon
                  message={
                    isFa
                      ? 'چون بالانسر سرور فقط پینگ دیتاسنتر خارج تا سورف‌شارک را می‌سنجد، این بخش برای هر کشور یک Inbound مجزا می‌سازد و در یک SubBalancer (leastPing) قرار می‌دهد تا گوشی هر کاربر خودش بین ترکیه، بلغارستان، آلمان و... بهترین پینگ را انتخاب کند.'
                      : 'Creates per-country inbound routes plus a client-side leastPing SubBalancer so each user phone measures real end-to-end RTT across countries on their own ISP.'
                  }
                />
                <Radio.Group value={perUserMode} onChange={(e) => setPerUserMode(e.target.value)}>
                  <Radio.Button value="clean_single">
                    {isFa ? '۱ کانفیگ واحد و تمیز در گوشی مشتری (پیشنهادی)' : 'Clean Single Config (Recommended)'}
                  </Radio.Button>
                  <Radio.Button value="single_port">
                    {isFa ? 'چند مسیر روی ۱ پورت (vlessRoute)' : 'Multi-Route Single Port'}
                  </Radio.Button>
                  <Radio.Button value="clone">
                    {isFa ? 'کلون پورت مجزا' : 'Clone Ports'}
                  </Radio.Button>
                  <Radio.Button value="bind">
                    {isFa ? 'اتصال به Inboundهای موجود' : 'Bind Existing'}
                  </Radio.Button>
                </Radio.Group>

                {(perUserMode === 'clean_single' || perUserMode === 'single_port' || perUserMode === 'clone') && (
                  <Select
                    style={{ width: '100%' }}
                    placeholder={isFa ? 'انتخاب Inbound پایه (مستقیم یا پشت nginx-pro)' : 'Select Base Inbound'}
                    value={baseInboundId}
                    onChange={setBaseInboundId}
                    options={inbounds.map((ib) => ({
                      value: ib.id,
                      label: `${ib.remark || ib.tag} (${ib.protocol}:${ib.port})`,
                    }))}
                  />
                )}

                <Space wrap>
                  <Space>
                    <Switch checked={appAwareObs} onChange={setAppAwareObs} />
                    <Text>{isFa ? 'App-Aware Burst Observatory (Instagram + Google)' : 'App-Aware Burst Observatory'}</Text>
                  </Space>
                  <Space>
                    <Switch checked={blockQuic} onChange={setBlockQuic} />
                    <Text>{isFa ? 'رفع استاپ اینستاگرام (بلاک QUIC UDP:443)' : 'Anti-Stall Block QUIC (UDP:443)'}</Text>
                  </Space>
                  {perUserMode === 'single_port' && (
                    <Space>
                      <Switch checked={hideRawCountries} onChange={setHideRawCountries} />
                      <Text>{isFa ? 'مخفی کردن تک‌کشورها در لینک Raw' : 'Hide Countries in Raw Sub'}</Text>
                    </Space>
                  )}
                </Space>

                <Select
                  mode="multiple"
                  style={{ width: '100%' }}
                  placeholder={isFa ? 'انتخاب اوت‌باندهای کشورهای سورف‌شارک' : 'Select Surfshark Country Outbounds'}
                  value={selectedOutTags}
                  onChange={setSelectedOutTags}
                  options={existingSurfshark.map((o) => ({
                    value: o.tag || '',
                    label: o.tag || '',
                  }))}
                />

                <Input
                  value={balancerRemark}
                  onChange={(e) => setBalancerRemark(e.target.value)}
                  placeholder="Smart Auto-Best (Surfshark)"
                />

                <Button
                  type="primary"
                  icon={<ThunderboltOutlined />}
                  loading={perUserLoading}
                  onClick={() => void handleSetupPerUser()}
                >
                  {perUserMode === 'clean_single'
                    ? isFa
                      ? 'پاکسازی ساب روی ۱ کانفیگ واحد + بالانسر هوشمند'
                      : 'Apply Clean Single Config + Smart Balancer'
                    : isFa
                      ? 'ساخت خودکار مسیر کشورها + SubBalancer هوشمند'
                      : 'Create Per-User Smart Country Routing'}
                </Button>
              </Space>
            ),
          },
          {
            key: 'autopilot',
            label: isFa ? '۵. اتوپایلوت و سرورهای ایران' : '5. Autopilot & Iran IPs',
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Card
                  size="small"
                  title={isFa ? 'ثبت سرورهای ایران (برای تست پینگ واقعی به ایران)' : 'Registered Iran Servers'}
                >
                  <Space wrap style={{ marginBottom: 10 }}>
                    <Input
                      placeholder={isFa ? 'نام (مثلاً همراه اول / تانل ۱)' : 'Name (e.g. MCI Tunnel)'}
                      value={newIranName}
                      onChange={(e) => setNewIranName(e.target.value)}
                      style={{ width: 200 }}
                    />
                    <Input
                      placeholder="185.x.x.x:443"
                      value={newIranAddr}
                      onChange={(e) => setNewIranAddr(e.target.value)}
                      style={{ width: 200 }}
                    />
                    <Button
                      icon={<PlusOutlined />}
                      onClick={() => {
                        if (!newIranAddr.trim()) return;
                        const next = [
                          ...iranServers,
                          { name: newIranName.trim() || newIranAddr.trim(), address: newIranAddr.trim() },
                        ];
                        setIranServers(next);
                        setNewIranName('');
                        setNewIranAddr('');
                        void handleSaveIranServers(next);
                      }}
                    >
                      {isFa ? 'افزودن' : 'Add'}
                    </Button>
                  </Space>
                  <Space wrap>
                    {iranServers.map((srv, idx) => (
                      <Tag
                        key={`${srv.address}-${idx}`}
                        closable
                        color="blue"
                        onClose={() => {
                          const next = iranServers.filter((_, i) => i !== idx);
                          setIranServers(next);
                          void handleSaveIranServers(next);
                        }}
                      >
                        {srv.name}: {srv.address}
                      </Tag>
                    ))}
                    {iranServers.length === 0 && (
                      <Text type="secondary">
                        {isFa ? 'هنوز سرور ایرانی ثبت نشده است.' : 'No Iran servers registered yet.'}
                      </Text>
                    )}
                  </Space>
                </Card>

                <Card
                  size="small"
                  title={isFa ? 'چرخش و بنچمارک خودکار ساعتی (Autopilot)' : 'Scheduled Auto-Benchmark & Rotate'}
                >
                  <Space direction="vertical" style={{ width: '100%' }} size="small">
                    <Space wrap>
                      <Switch
                        checked={autoRotate.enabled}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, enabled: v }))}
                      />
                      <Text strong>{isFa ? 'فعال‌سازی اتوپایلوت' : 'Enable Autopilot'}</Text>
                      <Select
                        style={{ width: 150 }}
                        value={autoRotate.intervalHours}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, intervalHours: v }))}
                        options={[
                          { value: 1, label: isFa ? 'هر ۱ ساعت' : 'Every 1h' },
                          { value: 3, label: isFa ? 'هر ۳ ساعت' : 'Every 3h' },
                          { value: 6, label: isFa ? 'هر ۶ ساعت' : 'Every 6h' },
                          { value: 12, label: isFa ? 'هر ۱۲ ساعت' : 'Every 12h' },
                          { value: 24, label: isFa ? 'هر ۲۴ ساعت' : 'Every 24h' },
                        ]}
                      />
                      <InputNumber
                        min={2}
                        max={30}
                        addonBefore={isFa ? 'Top N' : 'Top N'}
                        value={autoRotate.topN}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, topN: v || 6 }))}
                        style={{ width: 125 }}
                      />
                      <Select
                        style={{ width: 180 }}
                        value={autoRotate.scope}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, scope: v }))}
                        options={[
                          { value: 'nearby', label: isFa ? 'کشورهای نزدیک و سریع' : 'Nearby Tier-1' },
                          { value: 'all', label: isFa ? 'همه کشورهای دنیا' : 'All Countries' },
                          { value: 'custom', label: isFa ? 'کشورهای انتخابی' : 'Custom' },
                        ]}
                      />
                    </Space>
                    <Select
                      allowClear
                      style={{ width: '100%' }}
                      placeholder={isFa ? 'Inbound هدف (مثلاً auto:2057)' : 'Target Single Inbound'}
                      value={autoRotate.targetInboundId}
                      onChange={(v) => setAutoRotate((prev) => ({ ...prev, targetInboundId: v }))}
                      options={inbounds.map((ib) => ({
                        value: ib.id,
                        label: `${ib.remark || ib.tag} (${ib.protocol}:${ib.port})`,
                      }))}
                    />
                    {autoRotate.lastRotateSummary && (
                      <Alert type="info" showIcon message={autoRotate.lastRotateSummary} />
                    )}
                    <Space wrap>
                      <Button
                        type="primary"
                        icon={<SaveOutlined />}
                        loading={rotateSaving || iranSaving}
                        onClick={() => void handleSaveAutoRotate()}
                      >
                        {isFa ? 'ذخیره تنظیمات اتوپایلوت' : 'Save Autopilot'}
                      </Button>
                      <Button
                        icon={<ThunderboltOutlined />}
                        loading={rotateRunning}
                        onClick={() => void handleRotateNow()}
                      >
                        {isFa ? 'تست و چرخش خودکار همین الان' : 'Rotate Now'}
                      </Button>
                    </Space>
                  </Space>
                </Card>
              </Space>
            ),
          },
        ]}
      />
    </Modal>
  );
}
