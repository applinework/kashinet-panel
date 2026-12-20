import { useCallback, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Select, Switch } from 'antd';

import { selectTagRender } from '@/components/form';
import { SettingListItem } from '@/components/ui';
import type { XraySettingsValue, SetTemplate } from '@/hooks/useXraySetting';
import {
  BITTORRENT_PROTOCOLS,
  BLOCK_DOMAINS_OPTIONS,
  DOMAINS_OPTIONS,
  IPS_OPTIONS,
  SERVICES_OPTIONS,
  directSettings,
  ipv4Settings,
} from '../basics/constants';
import {
  getDefaultOutboundTag,
  ruleGetter,
  ruleSetter,
  setDefaultOutboundTag,
  syncOutbound,
} from '../basics/helpers';

interface RoutingBasicProps {
  templateSettings: XraySettingsValue | null;
  setTemplateSettings: SetTemplate;
}

export default function RoutingBasic({ templateSettings, setTemplateSettings }: RoutingBasicProps) {
  const { t } = useTranslation();

  const mutate = useCallback(
    (mutator: (next: XraySettingsValue) => void) => {
      setTemplateSettings((prev) => {
        if (!prev) return prev;
        const clone = JSON.parse(JSON.stringify(prev)) as XraySettingsValue;
        mutator(clone);
        return clone;
      });
    },
    [setTemplateSettings],
  );

  const blockedIPs = ruleGetter(templateSettings, 'blocked', 'ip');
  const blockedDomains = ruleGetter(templateSettings, 'blocked', 'domain');
  const blockedProtocols = ruleGetter(templateSettings, 'blocked', 'protocol');
  const directIPs = ruleGetter(templateSettings, 'direct', 'ip');
  const directDomains = ruleGetter(templateSettings, 'direct', 'domain');
  const ipv4Domains = ruleGetter(templateSettings, 'IPv4', 'domain');

  const torrentActive = BITTORRENT_PROTOCOLS.every((p) => blockedProtocols.includes(p));
  const adsDomains = ['geosite:category-ads-all', 'ext:geosite_IR.dat:category-ads-all'];
  const adsBlockActive = adsDomains.some((d) => blockedDomains.includes(d));
  const quicBlockActive = useMemo(() => {
    const rules = templateSettings?.routing?.rules ?? [];
    return rules.some(
      (r) =>
        r?.outboundTag === 'blocked'
        && String(r?.port ?? '') === '443'
        && String(r?.network ?? '').toLowerCase() === 'udp',
    );
  }, [templateSettings?.routing?.rules]);
  const applyIranPreset = useCallback(() => {
    mutate((tt) => {
      if (!tt.routing) tt.routing = { domainStrategy: 'IPIfNonMatch', rules: [] };
      if (!Array.isArray(tt.routing.rules)) tt.routing.rules = [];
      tt.routing.rules = tt.routing.rules.filter(
        (r) =>
          !(
            r?.outboundTag === 'blocked'
            && String(r?.port ?? '') === '443'
            && String(r?.network ?? '').toLowerCase() === 'udp'
          ),
      );
      tt.routing.rules.unshift({
        type: 'field',
        port: '443',
        network: 'udp',
        outboundTag: 'blocked',
      });
      const nextProto = Array.from(new Set([...ruleGetter(tt, 'blocked', 'protocol'), ...BITTORRENT_PROTOCOLS]));
      ruleSetter(tt, 'blocked', 'protocol', nextProto);
      const nextDomains = Array.from(
        new Set([...ruleGetter(tt, 'blocked', 'domain'), ...adsDomains, 'ext:geosite_IR.dat:ir']),
      );
      ruleSetter(tt, 'blocked', 'domain', nextDomains);
      const nextIPs = Array.from(
        new Set([...ruleGetter(tt, 'blocked', 'ip'), 'geoip:private', 'ext:geoip_IR.dat:ir']),
      );
      ruleSetter(tt, 'blocked', 'ip', nextIPs);
    });
  }, [mutate]);
  const defaultOutboundTag = getDefaultOutboundTag(templateSettings);
  const defaultOutboundOptions = useMemo(() => {
    const tags = new Set<string>(['direct', 'blocked']);
    for (const o of templateSettings?.outbounds ?? []) {
      if (o?.tag) tags.add(o.tag);
    }
    return [...tags].map((value) => ({ label: value, value }));
  }, [templateSettings?.outbounds]);

  return (
    <>
      <Alert
        type="warning"
        showIcon
        className="mb-12 hint-alert"
        title={t('pages.xray.blockConnectionsConfigsDesc')}
      />

      <SettingListItem
        title={t('pages.xray.defaultOutbound')}
        description={t('pages.xray.defaultOutboundDesc')}
        paddings="small"
        control={
          <Select
            value={defaultOutboundTag}
            style={{ width: '100%' }}
            options={defaultOutboundOptions}
            onChange={(tag) => mutate((tt) => setDefaultOutboundTag(tt, tag))}
          />
        }
      />

      <SettingListItem
        title={t('pages.xray.Torrent')}
        paddings="small"
        control={
          <Switch
            checked={torrentActive}
            onChange={(checked) =>
              mutate((tt) => {
                const next = checked
                  ? [...blockedProtocols, ...BITTORRENT_PROTOCOLS]
                  : blockedProtocols.filter((d) => !BITTORRENT_PROTOCOLS.includes(d));
                ruleSetter(tt, 'blocked', 'protocol', next);
              })
            }
          />
        }
      />

      <SettingListItem
        title="Instagram & Mobile Boost (Block QUIC / UDP 443)"
        description="Prevents 2-5s QUIC stall on Instagram Reels & mobile TCP configs (keep OFF for Hysteria2-only servers)"
        paddings="small"
        control={
          <Switch
            checked={quicBlockActive}
            onChange={(checked) =>
              mutate((tt) => {
                if (!tt.routing) tt.routing = { domainStrategy: 'IPIfNonMatch', rules: [] };
                if (!Array.isArray(tt.routing.rules)) tt.routing.rules = [];
                tt.routing.rules = tt.routing.rules.filter(
                  (r) =>
                    !(
                      r?.outboundTag === 'blocked'
                      && String(r?.port ?? '') === '443'
                      && String(r?.network ?? '').toLowerCase() === 'udp'
                    ),
                );
                if (checked) {
                  tt.routing.rules.unshift({
                    type: 'field',
                    port: '443',
                    network: 'udp',
                    outboundTag: 'blocked',
                  });
                }
              })
            }
          />
        }
      />

      <SettingListItem
        title="Block Ads (AdBlock)"
        description="Blocks geosite:category-ads-all & Iranian ad domains automatically"
        paddings="small"
        control={
          <Switch
            checked={adsBlockActive}
            onChange={(checked) =>
              mutate((tt) => {
                const next = checked
                  ? Array.from(new Set([...blockedDomains, ...adsDomains]))
                  : blockedDomains.filter((d) => !adsDomains.includes(d));
                ruleSetter(tt, 'blocked', 'domain', next);
              })
            }
          />
        }
      />

      <SettingListItem
        title="Iran Network One-Click Preset (قوانین نت ایران)"
        description="Automatically blocks QUIC (UDP 443), Ads, BitTorrent, Private IPs & Iran IPs/Domains"
        paddings="small"
        control={
          <Button type="primary" size="small" onClick={applyIranPreset}>
            Apply Iran Preset
          </Button>
        }
      />

      <SettingListItem
        title={t('pages.xray.blockips')}
        paddings="small"
        control={
          <Select
            mode="tags"
            tagRender={selectTagRender}
            value={blockedIPs}
            style={{ width: '100%' }}
            options={IPS_OPTIONS}
            onChange={(v) => mutate((tt) => ruleSetter(tt, 'blocked', 'ip', v))}
          />
        }
      />

      <SettingListItem
        title={t('pages.xray.blockdomains')}
        paddings="small"
        control={
          <Select
            mode="tags"
            tagRender={selectTagRender}
            value={blockedDomains}
            style={{ width: '100%' }}
            options={BLOCK_DOMAINS_OPTIONS}
            onChange={(v) => mutate((tt) => ruleSetter(tt, 'blocked', 'domain', v))}
          />
        }
      />

      <Alert
        type="warning"
        showIcon
        className="mb-12 hint-alert"
        title={t('pages.xray.directConnectionsConfigsDesc')}
      />

      <SettingListItem
        title={t('pages.xray.directips')}
        paddings="small"
        control={
          <Select
            mode="tags"
            tagRender={selectTagRender}
            value={directIPs}
            style={{ width: '100%' }}
            options={IPS_OPTIONS}
            onChange={(v) =>
              mutate((tt) => {
                ruleSetter(tt, 'direct', 'ip', v);
                syncOutbound(tt, 'direct', directSettings);
              })
            }
          />
        }
      />

      <SettingListItem
        title={t('pages.xray.directdomains')}
        paddings="small"
        control={
          <Select
            mode="tags"
            tagRender={selectTagRender}
            value={directDomains}
            style={{ width: '100%' }}
            options={DOMAINS_OPTIONS}
            onChange={(v) =>
              mutate((tt) => {
                ruleSetter(tt, 'direct', 'domain', v);
                syncOutbound(tt, 'direct', directSettings);
              })
            }
          />
        }
      />

      <SettingListItem
        title={t('pages.xray.ipv4Routing')}
        description={t('pages.xray.ipv4RoutingDesc')}
        paddings="small"
        control={
          <Select
            mode="tags"
            tagRender={selectTagRender}
            value={ipv4Domains}
            style={{ width: '100%' }}
            options={SERVICES_OPTIONS}
            onChange={(v) =>
              mutate((tt) => {
                ruleSetter(tt, 'IPv4', 'domain', v);
                syncOutbound(tt, 'IPv4', ipv4Settings);
              })
            }
          />
        }
      />
    </>
  );
}
