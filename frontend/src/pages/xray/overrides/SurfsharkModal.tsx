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

import { HttpUtil, Wireguard } from '@/utils';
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
  minPingMs?: number;
  maxPingMs?: number;
  maxJitterMs?: number;
  targetInboundId?: number;
  targetInboundIds?: number[];
  blockQuic: boolean;
  adaptiveMtu?: boolean;
  lastRotateAt?: number;
  lastRotateSummary?: string;
  lastRotateTags?: string[];
}

interface SurfsharkYouTubeAdFreeConfig {
  enabled: boolean;
  mode: 'split' | 'outbound_only';
  countryCodes?: string[];
  outboundTag?: string;
  balancerTag?: string;
  activeTags?: string[];
  activeCluster?: string;
  activeLocation?: string;
  activePingMs?: number;
  activeMbps?: number;
  keyConflictWarning?: string;
  updatedAt?: number;
}

const AD_FREE_YT_CODES = ['AL', 'MD', 'BA', 'AM', 'BS', 'KH', 'MN', 'MO'];

interface SurfsharkConfPeer {
  publicKey: string;
  endpoint: string;
  connectionName: string;
  countryCode?: string;
  resolvedIp?: string;
}

function isPlaceholderKey(val: string): boolean {
  const s = val.trim().toLowerCase();
  if (!s) return true;
  return s.includes('<') || s.includes('>') || s.includes('insert') || s.includes('private_key');
}

function parseWireGuardConfFiles(texts: string[]): {
  realPrivateKey: string;
  hasPlaceholderKey: boolean;
  address: string;
  peers: SurfsharkConfPeer[];
} {
  let realPrivateKey = '';
  let hasPlaceholderKey = false;
  let address = '';
  const peers: SurfsharkConfPeer[] = [];
  const seen = new Set<string>();
  for (const text of texts) {
    let section: 'none' | 'interface' | 'peer' = 'none';
    let curPeer: Partial<SurfsharkConfPeer> = {};
    const flushPeer = () => {
      if (curPeer.publicKey && curPeer.connectionName && !seen.has(curPeer.connectionName)) {
        seen.add(curPeer.connectionName);
        peers.push({
          publicKey: curPeer.publicKey,
          connectionName: curPeer.connectionName,
          endpoint: curPeer.endpoint || `${curPeer.connectionName}:51820`,
          countryCode: curPeer.countryCode,
        });
      }
      curPeer = {};
    };
    for (const rawLine of text.split(/\r?\n/)) {
      const line = rawLine.trim();
      if (!line || line.startsWith('#')) continue;
      if (line.startsWith('[')) {
        if (section === 'peer') flushPeer();
        const low = line.toLowerCase();
        section = low === '[peer]' ? 'peer' : low === '[interface]' ? 'interface' : 'none';
        continue;
      }
      const eq = line.indexOf('=');
      if (eq < 0) continue;
      const key = line.slice(0, eq).trim().toLowerCase();
      const val = line.slice(eq + 1).trim();
      if (section === 'interface') {
        if (key === 'privatekey') {
          if (isPlaceholderKey(val)) hasPlaceholderKey = true;
          else if (!realPrivateKey) realPrivateKey = val;
        } else if (key === 'address' && !address) {
          address = val;
        }
      } else if (section === 'peer') {
        if (key === 'publickey') {
          curPeer.publicKey = val;
        } else if (key === 'endpoint') {
          const host = val.split(':')[0].trim();
          curPeer.connectionName = host;
          curPeer.endpoint = val.includes(':') ? val : `${host}:51820`;
          const prefix = host.split('-')[0];
          if (prefix && prefix.length === 2) curPeer.countryCode = prefix.toUpperCase();
        }
      }
    }
    if (section === 'peer') flushPeer();
  }
  return { realPrivateKey, hasPlaceholderKey, address, peers };
}

interface SurfsharkKeyEntry {
  label?: string;
  privateKey: string;
  publicKey?: string;
}

interface SurfsharkKeyUsage {
  label: string;
  publicKey: string;
  outbounds?: string[];
  inbounds?: string[];
  status: 'free' | 'assigned' | 'conflict';
}

interface SurfsharkKeyConflict {
  keyLabel: string;
  publicKey: string;
  outbounds?: string[];
  inbounds?: string[];
  reason: 'multiple_outbounds' | 'multiple_inbounds' | 'both';
}

interface SurfsharkKeyAudit {
  totalKeys: number;
  assignedKeys: number;
  freeKeys: number;
  keyUsage: SurfsharkKeyUsage[];
  conflicts?: SurfsharkKeyConflict[];
}

interface SurfsharkIKEv2Tunnel {
  id: string;
  outboundTag: string;
  connectionName: string;
  countryCode?: string;
  location?: string;
  ifId: number;
  interfaceName: string;
  tableId: number;
  rulePriority: number;
  virtualIp?: string;
  exitIp?: string;
  status: string;
  lastError?: string;
  lastPingMs?: number;
  lastJitterMs?: number;
  lastIranPingMs?: number;
  lastPhonePingMs?: number;
  lastPacket64kOk?: boolean;
  lastDownloadMbps?: number;
  targetInboundIds?: number[];
  inboundTags?: string[];
  updatedAt?: number;
}

interface SurfsharkIKEv2BalancerConfig {
  enabled: boolean;
  targetInboundIds?: number[];
  inboundTags?: string[];
  outboundTags?: string[];
  autoSpeedIntervalMin?: number;
  activeFastestTag?: string;
  lastSpeedCheckAt?: number;
  updatedAt?: number;
}

interface SurfsharkIKEv2YouTubeConfig {
  enabled: boolean;
  mode?: 'inbound' | 'split';
  targetInboundIds?: number[];
  inboundTags?: string[];
  outboundTag?: string;
  connectionName?: string;
  location?: string;
  exitIp?: string;
  pingMs?: number;
  downloadMbps?: number;
  updatedAt?: number;
}

interface SurfsharkIKEv2Config {
  username?: string;
  password?: string;
  customCaCert?: string;
  hasCustomCa?: boolean;
  tunnels?: SurfsharkIKEv2Tunnel[];
  balancer?: SurfsharkIKEv2BalancerConfig;
  youtubeAdFree?: SurfsharkIKEv2YouTubeConfig;
  updatedAt?: number;
}

interface SurfsharkData {
  privateKey?: string;
  publicKey?: string;
  extraKeys?: SurfsharkKeyEntry[];
  address?: string;
  dns?: string[];
  connectionMode?: 'tunneled' | 'direct' | 'hybrid';
  iranServerAddr?: string;
  iranServers?: SurfsharkIranServer[];
  resolveDirectIp?: boolean;
  autoRotate?: SurfsharkAutoRotateConfig;
  youtubeAdFree?: SurfsharkYouTubeAdFreeConfig;
  ikev2?: SurfsharkIKEv2Config;
  recommendedMtu?: number;
  kernelTunSupported?: boolean;
  hasKey?: boolean;
  keyAudit?: SurfsharkKeyAudit;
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
  estimatedPhonePingMs?: number;
  zeroJitter?: boolean;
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
  const [resolveDirectIp, setResolveDirectIp] = useState<boolean>(true);
  const [addingSelected, setAddingSelected] = useState<boolean>(false);
  const [generatedPubKey, setGeneratedPubKey] = useState<string>('');
  const [pendingConfPeers, setPendingConfPeers] = useState<SurfsharkConfPeer[]>([]);
  const [extraKeyInput, setExtraKeyInput] = useState<string>('');
  const [extraKeyLabel, setExtraKeyLabel] = useState<string>('');
  const [keysSaving, setKeysSaving] = useState<boolean>(false);
  const [fixingKeys, setFixingKeys] = useState<boolean>(false);

  const keyPool = useMemo(() => {
    const out: SurfsharkKeyEntry[] = [];
    if (data?.privateKey) {
      out.push({ label: 'Primary', privateKey: data.privateKey, publicKey: data.publicKey });
    }
    for (const k of data?.extraKeys || []) {
      if (k.privateKey) out.push(k);
    }
    return out;
  }, [data?.privateKey, data?.publicKey, data?.extraKeys]);

  const allocateKeysForBatch = useCallback(
    (count: number, overwritingTags: string[] = []): string[] => {
      if (keyPool.length === 0) return Array(count).fill(data?.privateKey || '');
      const used = new Set<string>();
      const overwriteSet = new Set(overwritingTags);
      for (const ob of templateSettings?.outbounds || []) {
        if (ob.protocol !== 'wireguard') continue;
        if (ob.tag && overwriteSet.has(ob.tag)) continue;
        if (isRecord(ob.settings) && typeof ob.settings.secretKey === 'string' && ob.settings.secretKey) {
          used.add(ob.settings.secretKey);
        }
      }
      const picked: string[] = [];
      let reusedCount = 0;
      for (let i = 0; i < count; i++) {
        const free = keyPool.find((k) => !used.has(k.privateKey));
        if (free) {
          used.add(free.privateKey);
          picked.push(free.privateKey);
        } else {
          reusedCount++;
          picked.push(keyPool[i % keyPool.length].privateKey);
        }
      }
      if (reusedCount > 0) {
        messageApi.warning(
          isFa
            ? `تعداد کلید آزاد کافی نیست؛ ${reusedCount} اوت‌باند با کلید تکراری ساخته می‌شود. برای جلوگیری از قطعی، کلید جدید به استخر اضافه کنید.`
            : `Not enough free keys; ${reusedCount} outbound(s) will reuse an existing key. Add more keys to avoid disconnects.`,
        );
      }
      return picked;
    },
    [keyPool, data?.privateKey, templateSettings?.outbounds, messageApi, isFa],
  );

  const handleAutoFixKeys = async () => {
    setFixingKeys(true);
    try {
      const res = await HttpUtil.post('/panel/api/xray/surfshark/autoFixKeys', {}, JSON_OPTS);
      if (res?.success && res.obj) {
        const audit = res.obj as SurfsharkKeyAudit;
        setData((prev) => (prev ? { ...prev, keyAudit: audit } : prev));
        if (audit.conflicts && audit.conflicts.length > 0) {
          messageApi.warning(
            isFa
              ? `هنوز ${audit.conflicts.length} تداخل کلید باقی مانده — کلید جدید به استخر اضافه کنید.`
              : `${audit.conflicts.length} key conflict(s) remain — add more WireGuard keys to the pool.`,
          );
        } else {
          messageApi.success(
            isFa ? 'تمام تداخل‌های کلید برطرف شد!' : 'All key conflicts resolved!',
          );
        }
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Failed to fix key conflicts');
      }
    } finally {
      setFixingKeys(false);
    }
  };

  const handleSaveExtraKeys = async (nextKeys: SurfsharkKeyEntry[]) => {
    setKeysSaving(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/saveKeys',
        { extraKeys: nextKeys },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        setData(res.obj as SurfsharkData);
        messageApi.success(isFa ? 'استخر کلیدها ذخیره شد' : 'Multi-Key pool saved');
      } else {
        messageApi.error(res?.msg || 'Failed to save key pool');
      }
    } finally {
      setKeysSaving(false);
    }
  };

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

  const [phoneOverheadOffset, setPhoneOverheadOffset] = useState<number>(95);
  const [minPhonePing, setMinPhonePing] = useState<number>(30);
  const [maxPhonePing, setMaxPhonePing] = useState<number>(190);
  const [maxJitterMs, setMaxJitterMs] = useState<number>(20);
  const [minSpeedMbps, setMinSpeedMbps] = useState<number>(20);
  const [onlyPhoneQualified, setOnlyPhoneQualified] = useState<boolean>(false);

  const [ytMode, setYtMode] = useState<'split' | 'outbound_only'>('split');
  const [ytCountries, setYtCountries] = useState<string[]>(['AL', 'MD', 'BA']);
  const [ytMaxLocations, setYtMaxLocations] = useState<number>(2);
  const [ytCluster, setYtCluster] = useState<string>('');
  const [ytLoading, setYtLoading] = useState<boolean>(false);
  const [ytBenchLoading, setYtBenchLoading] = useState<boolean>(false);
  const [ytBenchResults, setYtBenchResults] = useState<ServerBenchResult[]>([]);

  const [ikev2User, setIkev2User] = useState<string>('');
  const [ikev2Pass, setIkev2Pass] = useState<string>('');
  const [ikev2CustomCA, setIkev2CustomCA] = useState<string>('');
  const [ikev2Cluster, setIkev2Cluster] = useState<string>('');
  const [ikev2InboundIds, setIkev2InboundIds] = useState<number[]>([]);
  const [ikev2IranIp, setIkev2IranIp] = useState<string>('');
  const [ikev2TimerMin, setIkev2TimerMin] = useState<number>(0);
  const [ikev2TestAllRunning, setIkev2TestAllRunning] = useState<boolean>(false);
  const [ikev2TestProgress, setIkev2TestProgress] = useState<string>('');
  const [ikev2ScanRunning, setIkev2ScanRunning] = useState<boolean>(false);
  const [ikev2ScanCount, setIkev2ScanCount] = useState<number>(5);
  const [ikev2ScanProgress, setIkev2ScanProgress] = useState<string>('');
  const [ikev2ScanResults, setIkev2ScanResults] = useState<
    Array<{
      connectionName: string;
      countryCode?: string;
      location?: string;
      connected: boolean;
      exitIp?: string;
      latencyMs?: number;
      jitterMs?: number;
      packet64kOk?: boolean;
      downloadMbps?: number;
      iranPingMs?: number;
      estPhonePingMs?: number;
      message?: string;
    }>
  >([]);
  const ikev2ScanStopRef = useRef<boolean>(false);
  const [ikev2Saving, setIkev2Saving] = useState<boolean>(false);
  const [ikev2BalInboundIds, setIkev2BalInboundIds] = useState<number[]>([]);
  const [ikev2BalOutTags, setIkev2BalOutTags] = useState<string[]>([]);
  const [ikev2BalInterval, setIkev2BalInterval] = useState<number>(60);
  const [ikev2BalLoading, setIkev2BalLoading] = useState<boolean>(false);
  const [ikev2YtMode, setIkev2YtMode] = useState<'inbound' | 'split'>('inbound');
  const [ikev2YtInboundIds, setIkev2YtInboundIds] = useState<number[]>([]);
  const [ikev2YtHost, setIkev2YtHost] = useState<string>('');
  const [ikev2YtLoading, setIkev2YtLoading] = useState<boolean>(false);
  const [ikev2Adding, setIkev2Adding] = useState<boolean>(false);
  const [ikev2BusyTag, setIkev2BusyTag] = useState<string>('');

  const [inbounds, setInbounds] = useState<InboundOption[]>([]);
  const [perUserMode, setPerUserMode] = useState<'clean_single' | 'single_port' | 'clone' | 'bind'>('clean_single');
  const [baseInboundId, setBaseInboundId] = useState<number | undefined>(undefined);
  const [baseInboundIds, setBaseInboundIds] = useState<number[]>([]);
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
    minPingMs: 30,
    maxPingMs: 190,
    maxJitterMs: 20,
    blockQuic: true,
    adaptiveMtu: true,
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
      setResolveDirectIp(d.resolveDirectIp !== false);
      if (d.autoRotate) {
        setAutoRotate({
          enabled: Boolean(d.autoRotate.enabled),
          intervalHours: d.autoRotate.intervalHours || 3,
          topN: d.autoRotate.topN || 6,
          scope: d.autoRotate.scope || 'nearby',
          countryCodes: d.autoRotate.countryCodes,
          minPingMs: d.autoRotate.minPingMs || 30,
          maxPingMs: d.autoRotate.maxPingMs || 190,
          maxJitterMs: d.autoRotate.maxJitterMs || 20,
          targetInboundId: d.autoRotate.targetInboundId,
          targetInboundIds: d.autoRotate.targetInboundIds?.length
            ? d.autoRotate.targetInboundIds
            : d.autoRotate.targetInboundId
              ? [d.autoRotate.targetInboundId]
              : [],
          blockQuic: d.autoRotate.blockQuic !== false,
          adaptiveMtu: d.autoRotate.adaptiveMtu !== false,
          lastRotateAt: d.autoRotate.lastRotateAt,
          lastRotateSummary: d.autoRotate.lastRotateSummary,
          lastRotateTags: d.autoRotate.lastRotateTags,
        });
      }
      if (d.youtubeAdFree) {
        setYtMode(d.youtubeAdFree.mode || 'split');
        if (Array.isArray(d.youtubeAdFree.countryCodes) && d.youtubeAdFree.countryCodes.length > 0) {
          setYtCountries(d.youtubeAdFree.countryCodes);
        }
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

  const addConfPeersAsOutbounds = async (peers: SurfsharkConfPeer[], privKey: string, addr?: string) => {
    if (!peers.length || !privKey) return;
    let ipMap: Record<string, string> = {};
    if (resolveDirectIp) {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/resolveIps',
        { connectionNames: peers.map((p) => p.connectionName) },
        JSON_OPTS,
      );
      if (res?.success && res.obj && typeof res.obj === 'object') {
        ipMap = res.obj as Record<string, string>;
      }
    }
    const confKeys = allocateKeysForBatch(
      peers.length,
      peers.map((p) => sanitizeTag(p.connectionName)),
    );
    const obs = peers.map((p, idx) => ({
      tag: sanitizeTag(p.connectionName),
      protocol: 'wireguard',
      streamSettings: { sockopt: { domainStrategy: 'UseIPv4' } },
      settings: {
        secretKey: idx === 0 && !confKeys[0] ? privKey : confKeys[idx] || privKey,
        address: [addr || data?.address || '10.14.0.2/32'],
        mtu,
        noKernelTun: !(useKernelTun && data?.kernelTunSupported !== false),
        peers: [
          {
            endpoint: `${ipMap[p.connectionName] || p.resolvedIp || p.connectionName}:51820`,
            publicKey: p.publicKey,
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
        ? `${obs.length} کشور از فایل .conf با موفقیت به اوت‌باندها اضافه شد!`
        : `Added ${obs.length} peer(s) from .conf file to outbounds!`,
    );
  };

  const handleSaveKey = async () => {
    const candidate = keyInput.trim();
    if (candidate && isPlaceholderKey(candidate) && !data?.hasKey) {
      messageApi.warning(
        isFa
          ? 'عبارت <insert_your_private_key_here> کلید واقعی نیست! کلید خصوصی خود را وارد کنید یا «ساخت جفت‌کلید جدید» را بزنید.'
          : 'Placeholder key detected. Enter your real WireGuard PrivateKey or click Generate Keypair.',
      );
      return;
    }
    if (!candidate && !data?.hasKey) {
      messageApi.warning(
        isFa ? 'لطفاً PrivateKey یا فایل .conf را وارد کنید' : 'Enter PrivateKey or .conf content',
      );
      return;
    }
    setLoading(true);
    try {
      const payload = {
        key: candidate || data?.privateKey || '',
        connectionMode: mode,
        resolveDirectIp,
      };
      const res = await HttpUtil.post('/panel/api/xray/surfshark/setKey', payload, JSON_OPTS);
      if (res?.success && res.obj) {
        const saved = res.obj as SurfsharkData & { parsedPeers?: SurfsharkConfPeer[] };
        setData(saved);
        setMtu(saved.recommendedMtu || defaultMtuForMode(mode));
        setKeyInput('');
        setGeneratedPubKey('');
        messageApi.success(
          isFa ? 'اطلاعات سورف‌شارک ذخیره شد' : 'Surfshark credentials saved successfully',
        );
        const peersToAdd = pendingConfPeers.length > 0 ? pendingConfPeers : saved.parsedPeers || [];
        if (peersToAdd.length > 0 && saved.privateKey) {
          await addConfPeersAsOutbounds(peersToAdd, saved.privateKey, saved.address);
          setPendingConfPeers([]);
        }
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

  const handleConfUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = e.target.files ? Array.from(e.target.files) : [];
    e.target.value = '';
    if (files.length === 0) return;
    const texts = await Promise.all(files.map((f) => f.text()));
    const parsed = parseWireGuardConfFiles(texts);

    if (parsed.peers.length > 0) {
      setClusters((prev) => {
        const existing = new Set(prev.map((c) => c.connectionName.toLowerCase()));
        const additions: SurfsharkCluster[] = [];
        for (const p of parsed.peers) {
          if (!existing.has(p.connectionName.toLowerCase())) {
            existing.add(p.connectionName.toLowerCase());
            additions.push({
              id: p.connectionName,
              country: p.countryCode || p.connectionName,
              countryCode: p.countryCode || 'XX',
              region: 'Imported',
              location: p.connectionName.split('.')[0] || p.connectionName,
              connectionName: p.connectionName,
              endpoint: p.endpoint,
              pubKey: p.publicKey,
              load: 0,
            });
          }
        }
        return additions.length > 0 ? [...additions, ...prev] : prev;
      });
      setSelectedNames((prev) => [
        ...new Set([...prev, ...parsed.peers.map((p) => p.connectionName)]),
      ]);
    }

    const activeKey =
      parsed.realPrivateKey ||
      (!isPlaceholderKey(keyInput) ? keyInput.trim() : '') ||
      data?.privateKey ||
      '';

    if (activeKey && parsed.peers.length > 0) {
      if (parsed.realPrivateKey) {
        setLoading(true);
        try {
          const res = await HttpUtil.post(
            '/panel/api/xray/surfshark/setKey',
            { key: texts[0], connectionMode: mode, resolveDirectIp },
            JSON_OPTS,
          );
          if (res?.success && res.obj) {
            setData(res.obj as SurfsharkData);
          }
        } finally {
          setLoading(false);
        }
      }
      await addConfPeersAsOutbounds(parsed.peers, activeKey, parsed.address);
      setPendingConfPeers([]);
      return;
    }

    if (parsed.realPrivateKey) {
      setKeyInput(parsed.realPrivateKey);
      messageApi.info(isFa ? 'فایل .conf خوانده شد؛ ذخیره را بزنید' : '.conf loaded — click Save');
      return;
    }

    if (parsed.hasPlaceholderKey || parsed.peers.length > 0) {
      setPendingConfPeers(parsed.peers);
      setActiveTab('account');
      const names = parsed.peers.map((p) => p.connectionName.split('.')[0]).join(', ');
      messageApi.warning(
        isFa
          ? `فایل کشور (${names || 'Peer'}) خوانده شد، اما کلید خصوصی ندارد (<insert_your_private_key_here>). کلید را وارد یا تولید کنید و ذخیره را بزنید.`
          : `Loaded ${parsed.peers.length} peer(s) (${names}), but .conf has a placeholder PrivateKey. Enter or generate your key, then click Save.`,
      );
    }
  };

  const handleToggleResolveDirectIp = async (next: boolean) => {
    setResolveDirectIp(next);
    setPhoneOverheadOffset(next ? 20 : 95);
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
    secretKeyOverride?: string,
  ) => ({
    tag: sanitizeTag(cluster.connectionName),
    protocol: 'wireguard',
    streamSettings: {
      sockopt: {
        domainStrategy: 'UseIPv4',
      },
    },
    settings: {
      secretKey: secretKeyOverride || data?.privateKey || '',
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
    const chosenKeys = allocateKeysForBatch(
      chosen.length,
      chosen.map((c) => sanitizeTag(c.connectionName)),
    );
    const obs = chosen.map((c, idx) => buildOutbound(c, undefined, ipMap[c.connectionName], chosenKeys[idx]));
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
    const topKeys = allocateKeysForBatch(
      top.length,
      top.map((s) => sanitizeTag(s.connectionName)),
    );
    const obs = top.map((s, idx) => ({
      tag: sanitizeTag(s.connectionName),
      protocol: 'wireguard',
      streamSettings: {
        sockopt: {
          domainStrategy: 'UseIPv4',
        },
      },
      settings: {
        secretKey: topKeys[idx],
        address: [data.address || '10.14.0.2/32'],
        mtu: benchResult.recommendedMtu || mtu,
        noKernelTun: !(useKernelTun && data.kernelTunSupported !== false),
        peers: [
          {
            endpoint: `${s.resolvedIp || s.connectionName}:51820`,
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

  const getEstPhonePing = useCallback(
    (r: ServerBenchResult): number => {
      if (!r.success) return 0;
      if (r.iranPingMs && r.iranPingMs > 0) return r.iranPingMs + 35;
      return r.pingMs + phoneOverheadOffset;
    },
    [phoneOverheadOffset],
  );

  const qualifiedPhoneServers = useMemo(() => {
    if (!benchResult?.serverResults) return [];
    return benchResult.serverResults
      .filter((s) => {
        if (!s.success || !s.fragmentationOk) return false;
        const est = getEstPhonePing(s);
        return (
          est >= minPhonePing &&
          est <= maxPhonePing &&
          s.jitterMs <= maxJitterMs &&
          s.downloadMbps >= minSpeedMbps
        );
      })
      .sort((a, b) => a.jitterMs - b.jitterMs || b.score - a.score);
  }, [benchResult, getEstPhonePing, minPhonePing, maxPhonePing, maxJitterMs, minSpeedMbps]);

  const displayedBenchResults = useMemo(() => {
    if (!benchResult?.serverResults) return [];
    return onlyPhoneQualified ? qualifiedPhoneServers : benchResult.serverResults;
  }, [benchResult, onlyPhoneQualified, qualifiedPhoneServers]);

  const handleApplyPhoneQualified = () => {
    if (!benchResult || !data?.privateKey || qualifiedPhoneServers.length === 0) return;
    const count = Math.max(1, Math.min(balancerTopN, qualifiedPhoneServers.length));
    const chosen = qualifiedPhoneServers.slice(0, count);
    const chosenKeys = allocateKeysForBatch(
      chosen.length,
      chosen.map((s) => sanitizeTag(s.connectionName)),
    );
    const obs = chosen.map((s, idx) => ({
      tag: sanitizeTag(s.connectionName),
      protocol: 'wireguard',
      streamSettings: { sockopt: { domainStrategy: 'UseIPv4' } },
      settings: {
        secretKey: chosenKeys[idx],
        address: [data.address || '10.14.0.2/32'],
        mtu: benchResult.recommendedMtu || mtu,
        noKernelTun: !(useKernelTun && data.kernelTunSupported !== false),
        peers: [
          {
            endpoint: `${s.resolvedIp || s.connectionName}:51820`,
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
        ? `${obs.length} سرور بدون پرش (${minPhonePing}–${maxPhonePing}ms) با MTU ${benchResult.recommendedMtu} اعمال شدند`
        : `Applied ${obs.length} zero-jitter servers (${minPhonePing}–${maxPhonePing}ms)`,
    );
  };

  const handleSetupYouTubeAdFree = async (enabled: boolean, clusterOverride?: string) => {
    if (enabled && !data?.hasKey) {
      messageApi.warning(
        isFa ? 'ابتدا در تب اول کلید سورف‌شارک را ذخیره کنید' : 'Save your Surfshark key first',
      );
      setActiveTab('account');
      return;
    }
    setYtLoading(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/youtubeAdFree',
        {
          enabled,
          mode: ytMode,
          countryCodes: ytCountries.length > 0 ? ytCountries : AD_FREE_YT_CODES,
          connectionName: clusterOverride ?? ytCluster,
          maxLocations: ytMaxLocations,
        },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const yt = res.obj as SurfsharkYouTubeAdFreeConfig;
        setData((prev) => (prev ? { ...prev, youtubeAdFree: yt } : prev));
        messageApi.success(
          enabled
            ? isFa
              ? `یوتیوب بدون تبلیغ فعال شد (${yt.activeLocation || yt.activeCluster || 'OK'})`
              : `Ad-Free YouTube enabled (${yt.activeLocation || yt.activeCluster || 'OK'})`
            : isFa
              ? 'یوتیوب بدون تبلیغ غیرفعال شد'
              : 'Ad-Free YouTube disabled',
        );
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Ad-Free YouTube setup failed');
      }
    } finally {
      setYtLoading(false);
    }
  };

  const handleSaveIkev2Config = async (resetCa = false) => {
    setIkev2Saving(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/saveIkev2Config',
        {
          username: ikev2User.trim(),
          password: ikev2Pass.trim(),
          customCaCert: resetCa ? '' : ikev2CustomCA.trim(),
          resetCa,
        },
        JSON_OPTS,
      );
      if (res?.success) {
        messageApi.success(
          isFa
            ? resetCa
              ? 'گواهی به حالت پیش‌فرض Surfshark Root CA بازنشانی شد'
              : 'تنظیمات IKEv2 ذخیره شد'
            : resetCa
              ? 'Reset to embedded Surfshark Root CA'
              : 'IKEv2 settings saved',
        );
        if (resetCa) setIkev2CustomCA('');
        setIkev2Pass('');
        await loadAccount();
      } else {
        messageApi.error(res?.msg || 'Failed to save IKEv2 settings');
      }
    } finally {
      setIkev2Saving(false);
    }
  };

  const handleAddIkev2Tunnel = async () => {
    if (!ikev2Cluster) {
      messageApi.warning(isFa ? 'ابتدا یک لوکیشن انتخاب کنید' : 'Select a location first');
      return;
    }
    const found = clusters.find((c) => c.connectionName === ikev2Cluster);
    setIkev2Adding(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/addIkev2Tunnel',
        {
          connectionName: ikev2Cluster,
          countryCode: found?.countryCode || '',
          location: found?.location || '',
          targetInboundIds: ikev2InboundIds,
        },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const t = res.obj as SurfsharkIKEv2Tunnel;
        messageApi.success(
          isFa
            ? `اوت‌باند ${t.outboundTag} (${t.interfaceName}) ساخته شد${t.exitIp ? ` • IP: ${t.exitIp}` : ''}`
            : `Created ${t.outboundTag} (${t.interfaceName})`,
        );
        await loadAccount();
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Failed to create IKEv2 outbound');
        await loadAccount();
      }
    } finally {
      setIkev2Adding(false);
    }
  };

  const handleDeleteIkev2Tunnel = async (outboundTag: string) => {
    setIkev2BusyTag(outboundTag);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/deleteIkev2Tunnel',
        { outboundTag },
        JSON_OPTS,
      );
      if (res?.success) {
        messageApi.success(isFa ? `اوت‌باند ${outboundTag} حذف شد` : `Removed ${outboundTag}`);
        await loadAccount();
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Failed to delete IKEv2 outbound');
      }
    } finally {
      setIkev2BusyTag('');
    }
  };

  const handleTestIkev2Tunnel = async (outboundTag: string) => {
    setIkev2BusyTag(outboundTag);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/testIkev2Tunnel',
        { outboundTag, iranRelayAddr: ikev2IranIp.trim() },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const r = res.obj as {
          connected?: boolean;
          exitIp?: string;
          downloadMbps?: number;
          latencyMs?: number;
          jitterMs?: number;
          packet64kOk?: boolean;
          iranPingMs?: number;
          estPhonePingMs?: number;
          message?: string;
        };
        if (r.connected) {
          const iranPart = r.iranPingMs
            ? isFa
              ? ` | ایران↔خارج: ${r.iranPingMs}ms | گوشی≈${r.estPhonePingMs}ms`
              : ` | Iran: ${r.iranPingMs}ms | Phone≈${r.estPhonePingMs}ms`
            : '';
          messageApi.success(
            isFa
              ? `متصل ✅ | IP: ${r.exitIp} | پینگ: ${r.latencyMs}ms (نوسان ${r.jitterMs ?? 0}ms) | 64KB: ${r.packet64kOk ? '✓' : '✗'}${r.downloadMbps ? ` | ${r.downloadMbps} Mbps` : ''}${iranPart}`
              : `Connected | IP: ${r.exitIp} | ${r.latencyMs}ms (jitter ${r.jitterMs ?? 0}ms) | 64KB: ${r.packet64kOk ? 'OK' : 'FAIL'}${r.downloadMbps ? ` | ${r.downloadMbps} Mbps` : ''}${iranPart}`,
          );
        } else {
          messageApi.warning(r.message || (isFa ? 'پاسخی از تانل دریافت نشد' : 'No response from tunnel'));
        }
        await loadAccount();
      } else {
        messageApi.error(res?.msg || 'Test failed');
      }
    } finally {
      setIkev2BusyTag('');
    }
  };

  const handleTestAllIkev2Tunnels = useCallback(async () => {
    const list = data?.ikev2?.tunnels || [];
    if (list.length === 0 || ikev2TestAllRunning) return;
    setIkev2TestAllRunning(true);
    try {
      for (let i = 0; i < list.length; i++) {
        const t = list[i];
        setIkev2TestProgress(`${i + 1}/${list.length}`);
        setIkev2BusyTag(t.outboundTag);
        await HttpUtil.post(
          '/panel/api/xray/surfshark/testIkev2Tunnel',
          { outboundTag: t.outboundTag, iranRelayAddr: ikev2IranIp.trim() },
          JSON_OPTS,
        );
        await loadAccount();
      }
      messageApi.success(isFa ? 'تست همه تانل‌های IKEv2 کامل شد ✅' : 'All IKEv2 tunnels tested');
    } finally {
      setIkev2BusyTag('');
      setIkev2TestProgress('');
      setIkev2TestAllRunning(false);
    }
  }, [data?.ikev2?.tunnels, ikev2IranIp, ikev2TestAllRunning, isFa, loadAccount, messageApi]);

  useEffect(() => {
    if (!open || ikev2TimerMin <= 0) return;
    const id = window.setInterval(() => {
      void handleTestAllIkev2Tunnels();
    }, ikev2TimerMin * 60 * 1000);
    return () => window.clearInterval(id);
  }, [open, ikev2TimerMin, handleTestAllIkev2Tunnels]);

  const handleScanIkev2Locations = async () => {
    const tier1Hubs = [
      'de-fra.prod.surfshark.com',
      'nl-ams.prod.surfshark.com',
      'fr-par.prod.surfshark.com',
      'tr-ist.prod.surfshark.com',
      'at-vie.prod.surfshark.com',
      'ch-zur.prod.surfshark.com',
      'gb-lon.prod.surfshark.com',
      'it-mil.prod.surfshark.com',
      'ro-buc.prod.surfshark.com',
      'pl-waw.prod.surfshark.com',
      'de-ber.prod.surfshark.com',
      'se-sto.prod.surfshark.com',
    ];
    const seenHost = new Set<string>();
    const targets: SurfsharkCluster[] = [];
    for (const host of tier1Hubs) {
      if (targets.length >= ikev2ScanCount) break;
      const found = clusters.find((c) => c.connectionName === host);
      if (found && !seenHost.has(found.connectionName)) {
        seenHost.add(found.connectionName);
        targets.push(found);
      }
    }
    if (targets.length < ikev2ScanCount) {
      const preferred = ['DE', 'NL', 'TR', 'AT', 'FR', 'CH', 'RO', 'BG', 'PL', 'GB', 'IT', 'SE', 'FI'];
      for (const c of clusters) {
        if (targets.length >= ikev2ScanCount) break;
        if (preferred.includes(c.countryCode) && !seenHost.has(c.connectionName)) {
          seenHost.add(c.connectionName);
          targets.push(c);
        }
      }
    }
    if (targets.length === 0) {
      messageApi.warning(isFa ? 'لیست لوکیشن‌ها هنوز لود نشده است' : 'No clusters loaded');
      return;
    }
    ikev2ScanStopRef.current = false;
    setIkev2ScanResults([]);
    setIkev2ScanRunning(true);
    try {
      const collected: typeof ikev2ScanResults = [];
      for (let i = 0; i < targets.length; i++) {
        if (ikev2ScanStopRef.current) break;
        const c = targets[i];
        setIkev2ScanProgress(`${i + 1}/${targets.length} (${c.countryCode})`);
        const res = await HttpUtil.post(
          '/panel/api/xray/surfshark/probeIkev2Location',
          {
            connectionName: c.connectionName,
            countryCode: c.countryCode,
            location: c.location,
            iranRelayAddr: ikev2IranIp.trim(),
          },
          JSON_OPTS,
        );
        if (res?.success && res.obj) {
          collected.push(res.obj as (typeof ikev2ScanResults)[number]);
        } else {
          collected.push({
            connectionName: c.connectionName,
            countryCode: c.countryCode,
            location: c.location,
            connected: false,
            message: res?.msg || 'probe failed',
          });
        }
        if (ikev2ScanStopRef.current) break;
        const sorted = [...collected].sort((a, b) => {
          const aScoreTier = a.connected && a.packet64kOk ? 2 : a.connected ? 1 : 0;
          const bScoreTier = b.connected && b.packet64kOk ? 2 : b.connected ? 1 : 0;
          if (aScoreTier !== bScoreTier) return bScoreTier - aScoreTier;
          const aPerf = (a.downloadMbps || 0) * 4 - (a.latencyMs || 0) * 0.5 - (a.jitterMs || 0) * 0.5;
          const bPerf = (b.downloadMbps || 0) * 4 - (b.latencyMs || 0) * 0.5 - (b.jitterMs || 0) * 0.5;
          return bPerf - aPerf;
        });
        setIkev2ScanResults(sorted);
      }
    } finally {
      setIkev2ScanProgress('');
      setIkev2ScanRunning(false);
    }
  };

  const handleSetupIkev2Balancer = async (enabled: boolean) => {
    setIkev2BalLoading(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/setupIkev2Balancer',
        {
          enabled,
          targetInboundIds: ikev2BalInboundIds,
          outboundTags: ikev2BalOutTags,
          autoSpeedIntervalMin: ikev2BalInterval,
        },
        JSON_OPTS,
      );
      if (res?.success) {
        messageApi.success(
          isFa
            ? enabled
              ? 'بالانسر هوشمند IKEv2 (بدون قطعی) فعال شد ✅'
              : 'بالانسر IKEv2 غیرفعال شد'
            : enabled
              ? 'IKEv2 smart balancer enabled'
              : 'IKEv2 balancer disabled',
        );
        await loadAccount();
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Failed to configure IKEv2 balancer');
      }
    } finally {
      setIkev2BalLoading(false);
    }
  };

  const handleSetupIkev2YouTube = async (enabled: boolean) => {
    setIkev2YtLoading(true);
    try {
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/setupIkev2YouTube',
        {
          enabled,
          mode: ikev2YtMode,
          targetInboundIds: ikev2YtInboundIds,
          connectionName: ikev2YtHost,
        },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const y = res.obj as SurfsharkIKEv2YouTubeConfig;
        messageApi.success(
          isFa
            ? enabled
              ? `یوتیوب بدون تبلیغ (IKEv2) فعال شد ✅ ${y.location || ''} ${y.exitIp ? `• ${y.exitIp}` : ''}`
              : 'یوتیوب بدون تبلیغ IKEv2 غیرفعال شد'
            : enabled
              ? `Ad-Free YouTube IKEv2 active: ${y.location || y.outboundTag}`
              : 'Ad-Free YouTube IKEv2 disabled',
        );
        await loadAccount();
        onRefreshXrayData?.();
      } else {
        messageApi.error(res?.msg || 'Failed to configure Ad-Free YouTube IKEv2');
      }
    } finally {
      setIkev2YtLoading(false);
    }
  };

  const handleBenchYouTubeAdFree = async () => {
    if (!data?.hasKey) {
      messageApi.warning(
        isFa ? 'ابتدا در تب اول کلید سورف‌شارک را ذخیره کنید' : 'Save your Surfshark key first',
      );
      setActiveTab('account');
      return;
    }
    setYtBenchLoading(true);
    try {
      const codes = ytCountries.length > 0 ? ytCountries : AD_FREE_YT_CODES;
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/benchmark',
        {
          countryCodes: codes,
          maxServers: Math.max(4, codes.length),
          skipMtuSweep: true,
          connectionMode: mode,
          resolveDirectIp,
        },
        JSON_OPTS,
      );
      if (res?.success && res.obj) {
        const br = res.obj as BenchmarkResponse;
        setYtBenchResults(br.serverResults || []);
        messageApi.success(
          isFa ? 'بنچمارک کشورهای بدون تبلیغ انجام شد' : 'Ad-Free YouTube benchmark complete',
        );
      } else {
        messageApi.error(res?.msg || 'Benchmark failed');
      }
    } finally {
      setYtBenchLoading(false);
    }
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
    if (perUserMode === 'clean_single' && baseInboundIds.length === 0 && !baseInboundId) {
      messageApi.warning(
        isFa ? 'حداقل یک Inbound انتخاب کنید' : 'Select at least one inbound',
      );
      return;
    }
    if ((perUserMode === 'single_port' || perUserMode === 'clone') && !baseInboundId) {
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
      const effectiveIds =
        perUserMode === 'clean_single'
          ? baseInboundIds.length > 0
            ? baseInboundIds
            : baseInboundId
              ? [baseInboundId]
              : []
          : baseInboundId
            ? [baseInboundId]
            : [];
      const res = await HttpUtil.post(
        '/panel/api/xray/surfshark/perUserSetup',
        {
          mode: perUserMode,
          baseInboundId: effectiveIds[0] || 0,
          baseInboundIds: effectiveIds,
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
        const obj = res.obj as { keyConflicts?: SurfsharkKeyConflict[] } | undefined;
        if (obj?.keyConflicts && obj.keyConflicts.length > 0) {
          messageApi.warning(
            isFa
              ? `هشدار: ${obj.keyConflicts.length} کلید روی چند اوت‌باند/اینباند همزمان استفاده شده است.`
              : `Warning: ${obj.keyConflicts.length} key conflict(s) detected across outbounds/inbounds.`,
          );
        } else {
          messageApi.success(
            isFa
              ? 'مسیریابی هوشمند و بالانسر خودکار متصل شد'
              : 'Smart routing and auto-balancer applied',
          );
        }
        void loadAccount();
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
          {data?.hasKey && (
            <Tag color="geekblue">
              {isFa
                ? `استخر کلید: ${1 + (data.extraKeys?.length || 0)}`
                : `Keys: ${1 + (data.extraKeys?.length || 0)}`}
            </Tag>
          )}
          {data?.youtubeAdFree?.enabled && (
            <Tag color="red">
              {isFa
                ? `یوتیوب بدون تبلیغ: ${data.youtubeAdFree.activeLocation || 'فعال'}`
                : `YT Ad-Free: ${data.youtubeAdFree.activeLocation || 'Active'}`}
            </Tag>
          )}
        </Space>
        <Text type="secondary">
          {isFa ? `تعداد کلاسترهای زنده: ${clusters.length}` : `Live clusters: ${clusters.length}`}
        </Text>
      </div>

      {data?.keyAudit?.conflicts && data.keyAudit.conflicts.length > 0 && (
        <Alert
          type="error"
          showIcon
          style={{ marginBottom: 12 }}
          message={
            isFa
              ? `هشدار تداخل کلید! ${data.keyAudit.conflicts.length} کلید روی چند اوت‌باند/اینباند همزمان استفاده شده است`
              : `Key Conflict Warning! ${data.keyAudit.conflicts.length} key(s) shared across multiple outbounds/inbounds`
          }
          description={
            <Space direction="vertical" size={4} style={{ width: '100%' }}>
              {data.keyAudit.conflicts.map((c, idx) => (
                <Text key={`${c.publicKey}-${idx}`} style={{ fontSize: 12 }}>
                  <strong>{c.keyLabel}</strong>: {(c.outbounds || []).join(', ')}
                  {c.inbounds && c.inbounds.length > 0 ? ` (Inbounds: ${c.inbounds.join(', ')})` : ''}
                </Text>
              ))}
              <Button
                size="small"
                type="primary"
                danger
                loading={fixingKeys}
                onClick={() => void handleAutoFixKeys()}
              >
                {isFa ? 'تخصیص خودکار کلید یکتا' : 'Auto-Fix Keys'}
              </Button>
            </Space>
          }
        />
      )}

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
                  multiple
                  accept=".conf,.txt"
                  style={{ display: 'none' }}
                  onChange={(e) => void handleConfUpload(e)}
                />
                {pendingConfPeers.length > 0 && (
                  <Alert
                    type="warning"
                    showIcon
                    message={
                      isFa
                        ? `فایل کشور (${pendingConfPeers.map((p) => p.connectionName.split('.')[0]).join(', ')}) آماده است، اما فایل شما عبارت <insert_your_private_key_here> داشت. کلید خصوصی ۴۴ کاراکتری خود را وارد کنید (یا «ساخت جفت‌کلید جدید» را بزنید و PublicKey را در سایت سورف‌شارک ثبت کنید) و سپس «ذخیره کلید» را بزنید تا کشورها خودکار اضافه شوند.`
                        : `${pendingConfPeers.length} peer(s) queued (${pendingConfPeers.map((p) => p.connectionName.split('.')[0]).join(', ')}), waiting for a real WireGuard PrivateKey.`
                    }
                  />
                )}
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
                {(generatedPubKey || data?.publicKey) && (
                  <Input
                    readOnly
                    addonBefore="PublicKey"
                    value={generatedPubKey || data?.publicKey || ''}
                  />
                )}
                <Space wrap>
                  <Button icon={<UploadOutlined />} onClick={() => fileInputRef.current?.click()}>
                    {isFa ? 'آپلود فایل .conf' : 'Upload .conf'}
                  </Button>
                  <Button
                    icon={<ReloadOutlined />}
                    onClick={() => {
                      const pair = Wireguard.generateKeypair();
                      setKeyInput(pair.privateKey);
                      setGeneratedPubKey(pair.publicKey);
                      messageApi.info(
                        isFa
                          ? 'جفت‌کلید ساخته شد! PublicKey را در سایت سورف‌شارک ثبت کنید و سپس ذخیره را بزنید.'
                          : 'Keypair generated! Register the PublicKey in Surfshark, then click Save.',
                      );
                    }}
                  >
                    {isFa ? 'ساخت جفت‌کلید جدید' : 'Generate Keypair'}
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

                <Card
                  size="small"
                  title={
                    isFa
                      ? 'استخر کلیدهای چندگانه (Multi-Key Pool — ۱ کلید اختصاصی به ازای هر تونل در اتوپایلوت)'
                      : 'Multi-Key Pool (1 dedicated key per outbound in Autopilot & Balancer)'
                  }
                >
                  <Space direction="vertical" style={{ width: '100%' }} size="small">
                    <Space wrap>
                      <Input
                        placeholder={isFa ? 'نام (مثلاً Key-2)' : 'Label'}
                        value={extraKeyLabel}
                        onChange={(e) => setExtraKeyLabel(e.target.value)}
                        style={{ width: 130 }}
                      />
                      <Input
                        placeholder={isFa ? 'PrivateKey اضافی...' : 'Extra PrivateKey...'}
                        value={extraKeyInput}
                        onChange={(e) => setExtraKeyInput(e.target.value)}
                        style={{ width: 280 }}
                      />
                      <Button
                        icon={<PlusOutlined />}
                        loading={keysSaving}
                        onClick={() => {
                          const pk = extraKeyInput.trim();
                          if (!pk || isPlaceholderKey(pk)) return;
                          const next: SurfsharkKeyEntry[] = [
                            ...(data?.extraKeys || []),
                            { label: extraKeyLabel.trim() || `Key-${(data?.extraKeys?.length || 0) + 2}`, privateKey: pk },
                          ];
                          setExtraKeyInput('');
                          setExtraKeyLabel('');
                          void handleSaveExtraKeys(next);
                        }}
                      >
                        {isFa ? 'افزودن به استخر' : 'Add Key'}
                      </Button>
                    </Space>
                    <Space wrap>
                      {(data?.keyAudit?.keyUsage || []).map((ku, idx) => {
                        const color =
                          ku.status === 'conflict' ? 'red' : ku.status === 'assigned' ? 'blue' : 'green';
                        const labelText =
                          ku.status === 'conflict'
                            ? isFa
                              ? `تداخل: ${(ku.outbounds || []).join(', ')}`
                              : `CONFLICT: ${(ku.outbounds || []).join(', ')}`
                            : ku.status === 'assigned'
                              ? (ku.outbounds || []).join(', ')
                              : isFa
                                ? 'آزاد'
                                : 'Free';
                        return (
                          <Tag key={`${ku.publicKey}-${idx}`} color={color}>
                            {ku.label}: {labelText}
                          </Tag>
                        );
                      })}
                      {(data?.extraKeys || []).map((k, idx) => (
                        <Tag
                          key={`${k.publicKey || k.privateKey}-${idx}`}
                          closable
                          color="default"
                          onClose={() => {
                            const next = (data?.extraKeys || []).filter((_, i) => i !== idx);
                            void handleSaveExtraKeys(next);
                          }}
                        >
                          {isFa ? 'حذف' : 'Remove'} {k.label || `Key-${idx + 2}`}
                        </Tag>
                      ))}
                      {!(data?.extraKeys && data.extraKeys.length > 0) && (
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          {isFa
                            ? 'کلیدهای اضافی را اینجا اضافه کنید تا اتوپایلوت و بالانسر به هر کشور یک کلید جدا اختصاص دهند.'
                            : 'Add extra WireGuard keys so Autopilot assigns a dedicated key per exit.'}
                        </Text>
                      )}
                    </Space>
                  </Space>
                </Card>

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
                      icon={<UploadOutlined />}
                      onClick={() => fileInputRef.current?.click()}
                    >
                      {isFa ? 'آپلود فایل .conf کشورها' : 'Import .conf'}
                    </Button>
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
                    {benchResult.serverResults.length > 0 &&
                      benchResult.serverResults.every((s) => !s.success) && (
                        <Alert
                          type="warning"
                          showIcon
                          message={
                            isFa
                              ? 'هیچ‌کدام از سرورها پاسخ ندادند (0 ms). معمولاً به این دلیل است که این کلید خصوصی همزمان روی چندین سرور دیگر فعال است یا منقضی شده. در سایت سورف‌شارک یک جفت‌کلید جدید بسازید و ذخیره کنید.'
                              : 'All servers returned 0 ms. This usually means this WireGuard PrivateKey is already saturated on multiple other servers or revoked. Generate a fresh keypair in Surfshark and save it.'
                          }
                        />
                      )}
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

                    <Card
                      size="small"
                      title={
                        isFa
                          ? 'فیلتر هوشمند پینگ گوشی (۳۰ تا ۱۹۰ms) + بدون پرش پینگ + سرعت بالا'
                          : 'Smart Phone Ping (30–190ms) + Zero-Jitter + High-Speed Selector'
                      }
                    >
                      <Space wrap size={[10, 8]}>
                        <InputNumber
                          min={20}
                          max={300}
                          value={minPhonePing}
                          onChange={(v) => setMinPhonePing(v ?? 60)}
                          addonBefore={isFa ? 'از (ms)' : 'Min'}
                          style={{ width: 120 }}
                        />
                        <InputNumber
                          min={50}
                          max={500}
                          value={maxPhonePing}
                          onChange={(v) => setMaxPhonePing(v ?? 190)}
                          addonBefore={isFa ? 'تا (ms)' : 'Max'}
                          style={{ width: 120 }}
                        />
                        <InputNumber
                          min={5}
                          max={200}
                          value={maxJitterMs}
                          onChange={(v) => setMaxJitterMs(v ?? 25)}
                          addonBefore={isFa ? 'پرش ≤' : 'Jitter ≤'}
                          style={{ width: 125 }}
                        />
                        <InputNumber
                          min={1}
                          max={500}
                          value={minSpeedMbps}
                          onChange={(v) => setMinSpeedMbps(v ?? 20)}
                          addonBefore="Mbps ≥"
                          style={{ width: 125 }}
                        />
                        <InputNumber
                          min={0}
                          max={250}
                          value={phoneOverheadOffset}
                          onChange={(v) => setPhoneOverheadOffset(v ?? 95)}
                          addonBefore={isFa ? 'افست ایران' : 'Offset'}
                          style={{ width: 135 }}
                        />
                        <Space>
                          <Switch checked={onlyPhoneQualified} onChange={setOnlyPhoneQualified} />
                          <Text type="secondary">
                            {isFa ? 'فقط تاییدشده‌ها' : 'Qualified only'}
                          </Text>
                        </Space>
                        <Button
                          type="primary"
                          icon={<ThunderboltOutlined />}
                          disabled={qualifiedPhoneServers.length === 0}
                          onClick={handleApplyPhoneQualified}
                        >
                          {isFa
                            ? `اعمال سرورهای بدون پرش (${qualifiedPhoneServers.length})`
                            : `Apply Zero-Jitter (${qualifiedPhoneServers.length})`}
                        </Button>
                      </Space>
                    </Card>

                    <Table<ServerBenchResult>
                      size="small"
                      rowKey="connectionName"
                      pagination={false}
                      dataSource={displayedBenchResults}
                      columns={[
                        {
                          title: isFa ? 'سرور' : 'Server',
                          render: (_: unknown, r: ServerBenchResult) =>
                            `${countryFlag(r.countryCode)} ${r.country} - ${r.location}`,
                        },
                        {
                          title: isFa ? 'پینگ گوشی' : 'Phone Ping',
                          render: (_: unknown, r: ServerBenchResult) => {
                            const est = getEstPhonePing(r);
                            if (!est) return <Text type="secondary">-</Text>;
                            const ok = est >= minPhonePing && est <= maxPhonePing;
                            return <Tag color={ok ? 'green' : 'default'}>{est} ms</Tag>;
                          },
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
                        {
                          title: isFa ? 'پرش پینگ' : 'Jitter',
                          dataIndex: 'jitterMs',
                          render: (v: number) => (
                            <Tag color={v <= 15 ? 'green' : v <= 25 ? 'cyan' : 'red'}>
                              {v} ms {v <= 15 ? (isFa ? 'بدون پرش' : 'Stable') : v <= 25 ? (isFa ? 'پایدار' : 'OK') : isFa ? 'پرش‌دار' : 'Spiky'}
                            </Tag>
                          ),
                        },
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

                {perUserMode === 'clean_single' && (
                  <Select
                    mode="multiple"
                    style={{ width: '100%' }}
                    placeholder={isFa ? 'انتخاب همه Inboundهایی که به بالانسر هوشمند وصل شوند' : 'Select Inbounds to auto-route to Surfshark balancer'}
                    value={baseInboundIds}
                    onChange={(vals: number[]) => {
                      setBaseInboundIds(vals);
                      setBaseInboundId(vals[0]);
                    }}
                    options={inbounds.map((ib) => ({
                      value: ib.id,
                      label: `${ib.remark || ib.tag} (${ib.protocol}:${ib.port})`,
                    }))}
                  />
                )}
                {(perUserMode === 'single_port' || perUserMode === 'clone') && (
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
                    <Space wrap>
                      <Switch
                        checked={autoRotate.adaptiveMtu !== false}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, adaptiveMtu: v }))}
                      />
                      <Text>
                        {isFa
                          ? 'تنظیم خودکار و بدون قطعی MTU / MSS (1280) + BBR در ساعات مختلف (ضد افت سرعت)'
                          : 'Zero-Downtime Adaptive MTU / TCP MSS (1280) + BBR'}
                      </Text>
                    </Space>
                    <Space wrap>
                      <InputNumber
                        min={10}
                        max={200}
                        addonBefore={isFa ? 'پینگ از' : 'Min ms'}
                        value={autoRotate.minPingMs ?? 30}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, minPingMs: v ?? 30 }))}
                        style={{ width: 130 }}
                      />
                      <InputNumber
                        min={50}
                        max={500}
                        addonBefore={isFa ? 'پینگ تا' : 'Max ms'}
                        value={autoRotate.maxPingMs ?? 190}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, maxPingMs: v ?? 190 }))}
                        style={{ width: 130 }}
                      />
                      <InputNumber
                        min={5}
                        max={100}
                        addonBefore={isFa ? 'پرش ≤' : 'Jitter ≤'}
                        value={autoRotate.maxJitterMs ?? 20}
                        onChange={(v) => setAutoRotate((prev) => ({ ...prev, maxJitterMs: v ?? 20 }))}
                        style={{ width: 130 }}
                      />
                    </Space>
                    <Select
                      mode="multiple"
                      allowClear
                      style={{ width: '100%' }}
                      placeholder={isFa ? 'Inboundهای هدف برای اتصال خودکار به بالانسر' : 'Target Inbounds for auto-routing'}
                      value={autoRotate.targetInboundIds ?? (autoRotate.targetInboundId ? [autoRotate.targetInboundId] : [])}
                      onChange={(vals: number[]) =>
                        setAutoRotate((prev) => ({
                          ...prev,
                          targetInboundIds: vals,
                          targetInboundId: vals[0],
                        }))
                      }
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
          {
            key: 'yt-adfree',
            label: isFa ? '۶. یوتیوب بدون تبلیغ' : '6. Ad-Free YouTube',
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Alert
                  type="info"
                  showIcon
                  message={
                    isFa
                      ? 'یوتیوب در کشورهای آلبانی (AL)، مولداوی (MD)، باهاما (BS)، کامبوج (KH)، مغولستان (MN) و ماکائو (MO) هیچ تبلیغی پخش نمی‌کند. با حالت تفکیک هوشمند، فقط ترافیک یوتیوب از این لوکیشن‌ها رد می‌شود و اینستاگرام/تلگرام روی سرور اصلی و پرسرعت باقی می‌مانند.'
                      : 'YouTube serves zero video ads in Albania (AL), Moldova (MD), Bahamas (BS), Cambodia (KH), Mongolia (MN), and Macau (MO). Split-routing sends only geosite:youtube there while keeping all other traffic on your primary fast server.'
                  }
                />

                {data?.youtubeAdFree?.enabled && (
                  <Alert
                    type="success"
                    showIcon
                    message={
                      isFa
                        ? `فعال: ${data.youtubeAdFree.activeLocation || data.youtubeAdFree.activeCluster} (${data.youtubeAdFree.balancerTag ? `بالانسر ${data.youtubeAdFree.balancerTag}` : data.youtubeAdFree.outboundTag || 'ss-yt-adfree'})`
                        : `Active: ${data.youtubeAdFree.activeLocation || data.youtubeAdFree.activeCluster} (${data.youtubeAdFree.balancerTag || data.youtubeAdFree.mode})`
                    }
                    description={
                      data.youtubeAdFree.activeTags && data.youtubeAdFree.activeTags.length > 0
                        ? data.youtubeAdFree.activeTags.join(', ')
                        : undefined
                    }
                  />
                )}
                {data?.youtubeAdFree?.keyConflictWarning && (
                  <Alert
                    type="warning"
                    showIcon
                    message={data.youtubeAdFree.keyConflictWarning}
                  />
                )}

                <Radio.Group value={ytMode} onChange={(e) => setYtMode(e.target.value)}>
                  <Radio.Button value="split">
                    {isFa
                      ? 'تفکیک هوشمند خودکار (فقط یوتیوب بدون تبلیغ)'
                      : 'Auto Split-Route (geosite:youtube)'}
                  </Radio.Button>
                  <Radio.Button value="outbound_only">
                    {isFa
                      ? 'فقط ساخت اوت‌باند مجزا (ss-yt-adfree)'
                      : 'Dedicated Outbound Only (ss-yt-adfree)'}
                  </Radio.Button>
                </Radio.Group>

                <Row gutter={[12, 10]}>
                  <Col xs={24} md={12}>
                    <Select
                      mode="multiple"
                      style={{ width: '100%' }}
                      value={ytCountries}
                      onChange={setYtCountries}
                      placeholder={isFa ? 'کشورهای بدون تبلیغ' : 'Ad-Free Countries'}
                      options={AD_FREE_YT_CODES.map((code) => {
                        const match = clusters.find((c) => c.countryCode === code);
                        return {
                          value: code,
                          label: `${countryFlag(code)} ${match?.country || code} (${code})`,
                        };
                      })}
                    />
                  </Col>
                  <Col xs={24} md={12}>
                    <Select
                      allowClear
                      style={{ width: '100%' }}
                      value={ytCluster || undefined}
                      onChange={(v) => setYtCluster(v || '')}
                      placeholder={
                        isFa
                          ? 'انتخاب خودکار سریع‌ترین سرور (پیشنهادی)'
                          : 'Auto-pick fastest cluster (Recommended)'
                      }
                      options={clusters
                        .filter((c) => AD_FREE_YT_CODES.includes(c.countryCode))
                        .map((c) => ({
                          value: c.connectionName,
                          label: `${countryFlag(c.countryCode)} ${c.country} - ${c.location} (${c.load}%)`,
                        }))}
                    />
                  </Col>
                </Row>

                <Space wrap>
                  <InputNumber
                    min={1}
                    max={4}
                    addonBefore={isFa ? 'تعداد لوکیشن بالانسر' : 'YT Balancer Nodes'}
                    value={ytMaxLocations}
                    onChange={(v) => setYtMaxLocations(v ?? 2)}
                    style={{ width: 190 }}
                  />
                  <Button
                    type="primary"
                    icon={<ThunderboltOutlined />}
                    loading={ytLoading}
                    onClick={() => void handleSetupYouTubeAdFree(true)}
                  >
                    {isFa
                      ? 'تست سرعت و فعال‌سازی یوتیوب بدون تبلیغ'
                      : 'Enable Ad-Free YouTube'}
                  </Button>
                  <Button
                    icon={<RadarChartOutlined />}
                    loading={ytBenchLoading}
                    onClick={() => void handleBenchYouTubeAdFree()}
                  >
                    {isFa ? 'بنچمارک کشورهای بدون تبلیغ' : 'Benchmark Ad-Free Countries'}
                  </Button>
                  {data?.youtubeAdFree?.enabled && (
                    <Button
                      danger
                      icon={<DeleteOutlined />}
                      loading={ytLoading}
                      onClick={() => void handleSetupYouTubeAdFree(false)}
                    >
                      {isFa ? 'غیرفعال‌سازی' : 'Disable'}
                    </Button>
                  )}
                </Space>

                {ytBenchResults.length > 0 && (
                  <Table<ServerBenchResult>
                    size="small"
                    rowKey="connectionName"
                    pagination={false}
                    dataSource={ytBenchResults}
                    columns={[
                      {
                        title: isFa ? 'کشور / شهر' : 'Location',
                        render: (_: unknown, r: ServerBenchResult) =>
                          `${countryFlag(r.countryCode)} ${r.country} - ${r.location}`,
                      },
                      {
                        title: 'Ping',
                        dataIndex: 'pingMs',
                        render: (v: number) => (v > 0 ? `${v} ms` : '-'),
                      },
                      {
                        title: 'Jitter',
                        dataIndex: 'jitterMs',
                        render: (v: number) => (v > 0 ? `${v} ms` : '-'),
                      },
                      {
                        title: 'Mbps',
                        dataIndex: 'downloadMbps',
                        render: (v: number) => <strong>{v} Mbps</strong>,
                      },
                      {
                        title: '',
                        render: (_: unknown, r: ServerBenchResult) => (
                          <Button
                            size="small"
                            type="primary"
                            disabled={!r.success}
                            loading={ytLoading}
                            onClick={() => void handleSetupYouTubeAdFree(true, r.connectionName)}
                          >
                            {isFa ? 'فعال‌سازی همین سرور' : 'Use This'}
                          </Button>
                        ),
                      },
                    ]}
                  />
                )}
              </Space>
            ),
          },
          {
            key: 'ikev2',
            label: isFa ? 'IKEv2 (سرعت بالا)' : 'IKEv2 (Standalone)',
            children: (
              <Space direction="vertical" style={{ width: '100%' }} size="middle">
                <Alert
                  type="info"
                  showIcon
                  message={
                    isFa
                      ? 'اوت‌باند مستقل IKEv2 (strongSwan + xfrmN) — بدون بالانسر'
                      : 'Standalone IKEv2 Outbound (strongSwan + xfrmN)'
                  }
                  description={
                    isFa
                      ? 'گواهی Surfshark Root CA به‌صورت پیش‌فرض داخل پنل تعبیه شده است. هر لوکیشن روی یک اینترفیس ایزوله xfrmN ساخته می‌شود (بدون تغییر مسیر اصلی سرور یا DNS) و به‌عنوان اوت‌باند freedom مجزا در Xray ثبت می‌شود.'
                      : 'Surfshark Root CA is embedded by default. Each location gets an isolated xfrmN interface and standalone Xray freedom outbound without touching default routes or /etc/resolv.conf.'
                  }
                />

                <Card
                  size="small"
                  title={isFa ? '۱. اطلاعات حساب Manual Setup → IKEv2 و گواهی CA' : '1. IKEv2 Credentials & Root CA'}
                  extra={
                    <Tag color={data?.ikev2?.hasCustomCa ? 'purple' : 'green'}>
                      {data?.ikev2?.hasCustomCa
                        ? isFa ? 'گواهی سفارشی فعال' : 'Custom CA Active'
                        : isFa ? 'Surfshark Root CA پیش‌فرض فعال' : 'Default Surfshark CA Active'}
                    </Tag>
                  }
                >
                  <Space direction="vertical" style={{ width: '100%' }} size="small">
                    <Row gutter={[12, 10]}>
                      <Col xs={24} md={12}>
                        <Input
                          value={ikev2User}
                          onChange={(e) => setIkev2User(e.target.value)}
                          placeholder={
                            data?.ikev2?.username
                              ? isFa
                                ? `ذخیره‌شده: ${data.ikev2.username}`
                                : `Saved: ${data.ikev2.username}`
                              : isFa
                                ? 'یوزرنیم IKEv2 سورف‌شارک'
                                : 'Surfshark IKEv2 Username'
                          }
                        />
                      </Col>
                      <Col xs={24} md={12}>
                        <Input.Password
                          value={ikev2Pass}
                          onChange={(e) => setIkev2Pass(e.target.value)}
                          placeholder={
                            data?.ikev2?.password
                              ? isFa
                                ? 'پسورد ذخیره است (برای تغییر وارد کنید)'
                                : 'Password saved (enter to change)'
                              : isFa
                                ? 'پسورد IKEv2 سورف‌شارک'
                                : 'Surfshark IKEv2 Password'
                          }
                        />
                      </Col>
                    </Row>

                    <Input.TextArea
                      rows={3}
                      value={ikev2CustomCA}
                      onChange={(e) => setIkev2CustomCA(e.target.value)}
                      placeholder={
                        isFa
                          ? 'اختیاری: اگر بعداً گواهی Root CA جدیدی داشتید اینجا پیست کنید (PEM)...'
                          : 'Optional: paste a custom Root CA PEM certificate to override the embedded Surfshark CA...'
                      }
                    />

                    <Space wrap>
                      <Button
                        type="primary"
                        icon={<SaveOutlined />}
                        loading={ikev2Saving}
                        onClick={() => void handleSaveIkev2Config(false)}
                      >
                        {isFa ? 'ذخیره تنظیمات IKEv2' : 'Save IKEv2 Settings'}
                      </Button>
                      <label style={{ cursor: 'pointer' }}>
                        <input
                          type="file"
                          accept=".crt,.pem,.cer"
                          style={{ display: 'none' }}
                          onChange={async (e) => {
                            const f = e.target.files?.[0];
                            if (!f) return;
                            const txt = await f.text();
                            setIkev2CustomCA(txt.trim());
                            e.target.value = '';
                          }}
                        />
                        <Button icon={<UploadOutlined />} onClick={(ev) => (ev.currentTarget.previousSibling as HTMLInputElement)?.click()}>
                          {isFa ? 'آپلود فایل .crt / .pem جدید' : 'Upload .crt / .pem'}
                        </Button>
                      </label>
                      {data?.ikev2?.hasCustomCa && (
                        <Button
                          danger
                          loading={ikev2Saving}
                          onClick={() => void handleSaveIkev2Config(true)}
                        >
                          {isFa ? 'بازگشت به گواهی پیش‌فرض' : 'Reset to Default CA'}
                        </Button>
                      )}
                    </Space>
                  </Space>
                </Card>

                <Card
                  size="small"
                  title={isFa ? '۲. ساخت اوت‌باند IKEv2 و اتصال مستقیم به اینباند (اختیاری)' : '2. Create Standalone IKEv2 Outbound'}
                >
                  <Row gutter={[12, 10]} align="middle">
                    <Col xs={24} md={10}>
                      <Select
                        showSearch
                        style={{ width: '100%' }}
                        value={ikev2Cluster || undefined}
                        onChange={(v) => setIkev2Cluster(v)}
                        optionFilterProp="label"
                        placeholder={isFa ? 'انتخاب لوکیشن (مثلاً Frankfurt)' : 'Select location'}
                        options={clusters.map((c) => ({
                          value: c.connectionName,
                          label: `${countryFlag(c.countryCode)} ${c.country} - ${c.location} (${c.load}%)`,
                        }))}
                      />
                    </Col>
                    <Col xs={24} md={9}>
                      <Select
                        mode="multiple"
                        allowClear
                        style={{ width: '100%' }}
                        value={ikev2InboundIds}
                        onChange={setIkev2InboundIds}
                        placeholder={
                          isFa
                            ? 'اتصال مستقیم اینباندها (اختیاری - بدون بالانسر)'
                            : 'Bind inbounds directly (optional)'
                        }
                        options={inbounds.map((ib) => ({
                          value: ib.id,
                          label: `${ib.remark || ib.tag} (:${ib.port || ''})`,
                        }))}
                      />
                    </Col>
                    <Col xs={24} md={5}>
                      <Button
                        block
                        type="primary"
                        icon={<PlusOutlined />}
                        loading={ikev2Adding}
                        onClick={() => void handleAddIkev2Tunnel()}
                      >
                        {isFa ? 'ساخت اوت‌باند' : 'Create'}
                      </Button>
                    </Col>
                  </Row>
                </Card>

                <Space wrap size="small">
                  <Input
                    size="small"
                    allowClear
                    style={{ width: 220 }}
                    value={ikev2IranIp}
                    onChange={(e) => setIkev2IranIp(e.target.value)}
                    placeholder={isFa ? 'آی‌پی سرور ایران (رله)' : 'Iran relay IP (optional)'}
                  />
                  <Button
                    size="small"
                    icon={<RadarChartOutlined />}
                    loading={ikev2TestAllRunning}
                    disabled={!data?.ikev2?.tunnels?.length || ikev2ScanRunning}
                    onClick={() => void handleTestAllIkev2Tunnels()}
                  >
                    {ikev2TestAllRunning
                      ? `${isFa ? 'در حال تست' : 'Testing'} ${ikev2TestProgress}`
                      : isFa
                        ? 'تست همه تانل‌ها'
                        : 'Test All Tunnels'}
                  </Button>
                  <Select
                    size="small"
                    style={{ width: 135 }}
                    value={ikev2TimerMin}
                    onChange={setIkev2TimerMin}
                    options={[
                      { value: 0, label: isFa ? 'تایمر: خاموش' : 'Timer: Off' },
                      { value: 5, label: isFa ? 'هر ۵ دقیقه' : 'Every 5 min' },
                      { value: 15, label: isFa ? 'هر ۱۵ دقیقه' : 'Every 15 min' },
                      { value: 30, label: isFa ? 'هر ۳۰ دقیقه' : 'Every 30 min' },
                    ]}
                  />
                  <Select
                    size="small"
                    style={{ width: 95 }}
                    value={ikev2ScanCount}
                    onChange={setIkev2ScanCount}
                    disabled={ikev2ScanRunning}
                    options={[
                      { value: 5, label: isFa ? '۵ کشور' : '5 locs' },
                      { value: 8, label: isFa ? '۸ کشور' : '8 locs' },
                      { value: 12, label: isFa ? '۱۲ کشور' : '12 locs' },
                    ]}
                  />
                  {ikev2ScanRunning ? (
                    <Button
                      size="small"
                      danger
                      onClick={() => {
                        ikev2ScanStopRef.current = true;
                        setIkev2ScanProgress('');
                        setIkev2ScanRunning(false);
                      }}
                    >
                      {isFa ? `توقف (${ikev2ScanProgress})` : `Stop (${ikev2ScanProgress})`}
                    </Button>
                  ) : (
                    <Button
                      size="small"
                      type="primary"
                      ghost
                      icon={<ThunderboltOutlined />}
                      disabled={ikev2TestAllRunning}
                      onClick={() => void handleScanIkev2Locations()}
                    >
                      {isFa ? 'اسکن دونه دونه لوکیشن‌ها' : 'Scan Locations 1-by-1'}
                    </Button>
                  )}
                </Space>

                {ikev2ScanResults.length > 0 && (
                  <Table
                    size="small"
                    rowKey="connectionName"
                    pagination={false}
                    dataSource={ikev2ScanResults}
                    columns={[
                      {
                        title: isFa ? 'لوکیشن' : 'Location',
                        render: (_: unknown, r: (typeof ikev2ScanResults)[number]) =>
                          `${r.countryCode ? `${countryFlag(r.countryCode)} ` : ''}${r.location || r.connectionName}`,
                      },
                      {
                        title: isFa ? 'پینگ / نوسان' : 'Ping / Jitter',
                        render: (_: unknown, r: (typeof ikev2ScanResults)[number]) =>
                          r.connected ? (
                            <Text>
                              {r.latencyMs ?? 0}ms (J{r.jitterMs ?? 0})
                              {r.iranPingMs ? ` • گوشی≈${r.estPhonePingMs}ms` : ''}
                            </Text>
                          ) : (
                            <Tag color="red">{r.message || 'Fail'}</Tag>
                          ),
                      },
                      {
                        title: '64KB / Mbps',
                        render: (_: unknown, r: (typeof ikev2ScanResults)[number]) =>
                          r.connected ? (
                            <Text strong>
                              {r.packet64kOk ? '✓' : '✗'} • {r.downloadMbps ?? 0} Mbps
                            </Text>
                          ) : (
                            '-'
                          ),
                      },
                      {
                        title: '',
                        render: (_: unknown, r: (typeof ikev2ScanResults)[number]) =>
                          r.connected ? (
                            <Button
                              size="small"
                              type="link"
                              onClick={() => setIkev2Cluster(r.connectionName)}
                            >
                              {isFa ? 'انتخاب' : 'Select'}
                            </Button>
                          ) : null,
                      },
                    ]}
                  />
                )}

                <Table<SurfsharkIKEv2Tunnel>
                  size="small"
                  rowKey="outboundTag"
                  pagination={false}
                  locale={{
                    emptyText: isFa ? 'هنوز تانل IKEv2 ساخته نشده است' : 'No IKEv2 tunnels yet',
                  }}
                  dataSource={data?.ikev2?.tunnels || []}
                  columns={[
                    {
                      title: isFa ? 'اوت‌باند / لوکیشن' : 'Outbound / Location',
                      render: (_: unknown, r: SurfsharkIKEv2Tunnel) => (
                        <Space direction="vertical" size={0}>
                          <Text strong>{r.outboundTag}</Text>
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            {r.countryCode ? `${countryFlag(r.countryCode)} ` : ''}
                            {r.location || r.connectionName}
                          </Text>
                        </Space>
                      ),
                    },
                    {
                      title: 'Interface / VIP',
                      render: (_: unknown, r: SurfsharkIKEv2Tunnel) => (
                        <Space direction="vertical" size={0}>
                          <Tag>{r.interfaceName}</Tag>
                          <Text type="secondary" style={{ fontSize: 12 }}>
                            {r.virtualIp || '-'}
                          </Text>
                        </Space>
                      ),
                    },
                    {
                      title: isFa ? 'وضعیت / Exit IP' : 'Status / Exit IP',
                      render: (_: unknown, r: SurfsharkIKEv2Tunnel) => (
                        <Space direction="vertical" size={2}>
                          <Space size={4}>
                            <Tag color={r.status === 'connected' ? 'green' : r.status === 'error' ? 'red' : 'gold'}>
                              {r.status}
                            </Tag>
                            <Text style={{ fontSize: 12 }}>{r.exitIp || r.lastError || '-'}</Text>
                          </Space>
                          {Boolean(r.lastPingMs || r.lastDownloadMbps) && (
                            <Text type="secondary" style={{ fontSize: 11 }}>
                              {r.lastPingMs ? `${r.lastPingMs}ms` : ''}
                              {r.lastJitterMs !== undefined ? ` • J${r.lastJitterMs}ms` : ''}
                              {r.lastPacket64kOk !== undefined ? ` • 64KB ${r.lastPacket64kOk ? '✓' : '✗'}` : ''}
                              {r.lastDownloadMbps ? ` • ${r.lastDownloadMbps} Mbps` : ''}
                              {r.lastIranPingMs ? ` • ایران ${r.lastIranPingMs}ms → گوشی≈${r.lastPhonePingMs}ms` : ''}
                            </Text>
                          )}
                        </Space>
                      ),
                    },
                    {
                      title: isFa ? 'اینباند متصل' : 'Inbounds',
                      render: (_: unknown, r: SurfsharkIKEv2Tunnel) =>
                        r.inboundTags && r.inboundTags.length > 0 ? (
                          <Space wrap size={4}>
                            {r.inboundTags.map((tg) => (
                              <Tag key={tg} color="blue">
                                {tg}
                              </Tag>
                            ))}
                          </Space>
                        ) : (
                          <Text type="secondary">-</Text>
                        ),
                    },
                    {
                      title: '',
                      render: (_: unknown, r: SurfsharkIKEv2Tunnel) => (
                        <Space>
                          <Button
                            size="small"
                            icon={<RadarChartOutlined />}
                            loading={ikev2BusyTag === r.outboundTag}
                            onClick={() => void handleTestIkev2Tunnel(r.outboundTag)}
                          >
                            {isFa ? 'تست' : 'Test'}
                          </Button>
                          <Button
                            size="small"
                            danger
                            icon={<DeleteOutlined />}
                            loading={ikev2BusyTag === r.outboundTag}
                            onClick={() => void handleDeleteIkev2Tunnel(r.outboundTag)}
                          />
                        </Space>
                      ),
                    },
                  ]}
                />

                <Card
                  size="small"
                  title={isFa ? '۳. بالانسر هوشمند IKEv2 (تغییر خودکار بدون قطعی)' : '3. IKEv2 Smart Balancer (Zero-Disconnect)'}
                  extra={
                    data?.ikev2?.balancer?.enabled ? (
                      <Tag color="green">
                        {isFa
                          ? `فعال • سریع‌ترین: ${data.ikev2.balancer.activeFastestTag || '-'}`
                          : `Active • ${data.ikev2.balancer.activeFastestTag || '-'}`}
                      </Tag>
                    ) : (
                      <Tag>{isFa ? 'غیرفعال' : 'Off'}</Tag>
                    )
                  }
                >
                  <Row gutter={[10, 8]} align="middle">
                    <Col xs={24} md={8}>
                      <Select
                        mode="multiple"
                        allowClear
                        size="small"
                        style={{ width: '100%' }}
                        value={ikev2BalInboundIds}
                        onChange={setIkev2BalInboundIds}
                        placeholder={isFa ? 'انتخاب اینباندها' : 'Select inbounds'}
                        options={inbounds.map((ib) => ({
                          value: ib.id,
                          label: `${ib.remark || ib.tag} (:${ib.port || ''})`,
                        }))}
                      />
                    </Col>
                    <Col xs={24} md={8}>
                      <Select
                        mode="multiple"
                        allowClear
                        size="small"
                        style={{ width: '100%' }}
                        value={ikev2BalOutTags}
                        onChange={setIkev2BalOutTags}
                        placeholder={isFa ? 'اوت‌باندها (خالی = همه IKEv2)' : 'Outbounds (empty = all IKEv2)'}
                        options={(data?.ikev2?.tunnels || [])
                          .filter((t) => !t.outboundTag.startsWith('ss-ikev2-yt-'))
                          .map((t) => ({ value: t.outboundTag, label: t.outboundTag }))}
                      />
                    </Col>
                    <Col xs={12} md={4}>
                      <Select
                        size="small"
                        style={{ width: '100%' }}
                        value={ikev2BalInterval}
                        onChange={setIkev2BalInterval}
                        options={[
                          { value: 0, label: isFa ? 'بررسی: دستی' : 'Check: Manual' },
                          { value: 30, label: isFa ? 'هر ۳۰ دقیقه' : 'Every 30m' },
                          { value: 60, label: isFa ? 'هر ۱ ساعت' : 'Every 1h' },
                          { value: 180, label: isFa ? 'هر ۳ ساعت' : 'Every 3h' },
                        ]}
                      />
                    </Col>
                    <Col xs={12} md={4}>
                      <Space size={4}>
                        <Button
                          size="small"
                          type="primary"
                          loading={ikev2BalLoading}
                          onClick={() => void handleSetupIkev2Balancer(true)}
                        >
                          {isFa ? 'فعال' : 'Enable'}
                        </Button>
                        {data?.ikev2?.balancer?.enabled && (
                          <Button
                            size="small"
                            danger
                            loading={ikev2BalLoading}
                            onClick={() => void handleSetupIkev2Balancer(false)}
                          >
                            {isFa ? 'خاموش' : 'Off'}
                          </Button>
                        )}
                      </Space>
                    </Col>
                  </Row>
                </Card>

                <Card
                  size="small"
                  title={isFa ? '۴. یوتیوب بدون تبلیغ (IKEv2 خودکار)' : '4. Ad-Free YouTube (IKEv2 Auto)'}
                  extra={
                    data?.ikev2?.youtubeAdFree?.enabled ? (
                      <Tag color="green">
                        {`${data.ikev2.youtubeAdFree.location || 'YT'} ${data.ikev2.youtubeAdFree.exitIp ? `• ${data.ikev2.youtubeAdFree.exitIp}` : ''}`}
                      </Tag>
                    ) : (
                      <Tag>{isFa ? 'غیرفعال' : 'Off'}</Tag>
                    )
                  }
                >
                  <Row gutter={[10, 8]} align="middle">
                    <Col xs={24} md={7}>
                      <Radio.Group size="small" value={ikev2YtMode} onChange={(e) => setIkev2YtMode(e.target.value)}>
                        <Radio.Button value="inbound">{isFa ? 'اینباند مجزا' : 'Dedicated Inbound'}</Radio.Button>
                        <Radio.Button value="split">{isFa ? 'فقط یوتیوب' : 'geosite:youtube'}</Radio.Button>
                      </Radio.Group>
                    </Col>
                    <Col xs={24} md={7}>
                      <Select
                        mode="multiple"
                        allowClear
                        size="small"
                        style={{ width: '100%' }}
                        value={ikev2YtInboundIds}
                        onChange={setIkev2YtInboundIds}
                        placeholder={isFa ? 'اینباند جدید / هدف' : 'Target inbound(s)'}
                        options={inbounds.map((ib) => ({
                          value: ib.id,
                          label: `${ib.remark || ib.tag} (:${ib.port || ''})`,
                        }))}
                      />
                    </Col>
                    <Col xs={24} md={6}>
                      <Select
                        allowClear
                        size="small"
                        style={{ width: '100%' }}
                        value={ikev2YtHost || undefined}
                        onChange={(v) => setIkev2YtHost(v || '')}
                        placeholder={isFa ? 'خودکار سریع‌ترین (AL/MD/BA/AM)' : 'Auto fastest (AL/MD/BA/AM)'}
                        options={[
                          { value: 'al-tia.prod.surfshark.com', label: '🇦🇱 Albania - Tirana' },
                          { value: 'md-chi.prod.surfshark.com', label: '🇲🇩 Moldova - Chisinau' },
                          { value: 'ba-sjj.prod.surfshark.com', label: '🇧🇦 Bosnia - Sarajevo' },
                          { value: 'am-evn.prod.surfshark.com', label: '🇦🇲 Armenia - Yerevan' },
                        ]}
                      />
                    </Col>
                    <Col xs={24} md={4}>
                      <Space size={4}>
                        <Button
                          size="small"
                          type="primary"
                          loading={ikev2YtLoading}
                          onClick={() => void handleSetupIkev2YouTube(true)}
                        >
                          {isFa ? 'فعال' : 'Enable'}
                        </Button>
                        {data?.ikev2?.youtubeAdFree?.enabled && (
                          <Button
                            size="small"
                            danger
                            loading={ikev2YtLoading}
                            onClick={() => void handleSetupIkev2YouTube(false)}
                          >
                            {isFa ? 'خاموش' : 'Off'}
                          </Button>
                        )}
                      </Space>
                    </Col>
                  </Row>
                </Card>
              </Space>
            ),
          },
        ]}
      />
    </Modal>
  );
}
