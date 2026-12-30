"use client";

import { Button, Collapse, Group, MultiSelect, SegmentedControl, Select, Stack, Switch, TextInput } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { type FormEvent, useState } from "react";

import { RuleTagsInput } from "@/components/services/rule-tags-input";
import { parseSource, type TagParseResult } from "@/lib/access-rules";
import { countryOptions } from "@/lib/countries";
import {
  draftFrom,
  MAX_PORTS,
  parsePortRange,
  payloadFrom,
  type PortForwardDraft,
  portPresets,
  protocolLabel
} from "@/lib/port-forwards";
import type { Node, PortForward, PortForwardPayload, PortProtocol } from "@/lib/types";

const protocols: PortProtocol[] = ["tcp", "udp", "tcp+udp"];

function parseAddress(raw: string): TagParseResult {
  return raw.trim().startsWith("!") ? { error: `${raw.trim()} is not a valid IP address or CIDR range` } : parseSource(raw);
}

export function PortForm({
  item,
  nodes,
  isSaving,
  onSubmit
}: {
  item: PortForward | null;
  nodes: Node[];
  isSaving: boolean;
  onSubmit: (payload: PortForwardPayload) => void;
}) {
  const [draft, setDraft] = useState<PortForwardDraft>(() => draftFrom(item));
  const [showErrors, setShowErrors] = useState(false);
  const hasRules =
    draft.ipAllowlist.length + draft.ipBlocklist.length + draft.allowedCountries.length + draft.blockedCountries.length > 0;
  const [accessOpen, { toggle: toggleAccess }] = useDisclosure(hasRules || draft.proxyProtocol);

  const update = (next: Partial<PortForwardDraft>) => setDraft((current) => ({ ...current, ...next }));

  const portsValid = parsePortRange(draft.ports) !== null;
  const targetPortValid = !draft.targetPort.trim() || parsePortRange(draft.targetPort)?.count === 1;
  const nameValid = draft.name.trim().length >= 2;
  const hostValid = draft.targetHost.trim().length > 0;

  const applyPreset = (label: string | null) => {
    const preset = portPresets.find((entry) => entry.label === label);
    if (preset) {
      update({ name: draft.name.trim() || preset.label, protocol: preset.protocol, ports: preset.ports, targetPort: "" });
    }
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    const payload = payloadFrom(draft, item !== null);
    if (!payload || !nameValid || !hostValid) {
      setShowErrors(true);
      return;
    }
    onSubmit(payload);
  };

  return (
    <form onSubmit={submit} noValidate>
      <Stack gap="md">
        {item ? null : (
          <Select label="Template" placeholder="Custom" data={portPresets.map((preset) => preset.label)} onChange={applyPreset} clearable />
        )}
        <TextInput
          label="Name"
          value={draft.name}
          onChange={(event) => update({ name: event.currentTarget.value })}
          error={showErrors && !nameValid ? "At least 2 characters" : null}
        />
        <SegmentedControl
          aria-label="Protocol"
          data={protocols.map((value) => ({ value, label: protocolLabel(value) }))}
          value={draft.protocol}
          onChange={(value) => update({ protocol: value as PortProtocol })}
        />
        <TextInput
          label="Public port"
          placeholder="25565 or 2456-2457"
          value={draft.ports}
          onChange={(event) => update({ ports: event.currentTarget.value })}
          error={showErrors && !portsValid ? `A port or a range of up to ${MAX_PORTS} ports` : null}
        />
        <Select
          label="Node"
          placeholder="Hub"
          data={nodes.map((node) => ({ value: String(node.id), label: node.name }))}
          value={draft.nodeID}
          onChange={(nodeID) => update({ nodeID })}
          searchable
          clearable
        />
        <Group grow align="flex-start">
          <TextInput
            label="Target host"
            placeholder="192.168.1.20"
            value={draft.targetHost}
            onChange={(event) => update({ targetHost: event.currentTarget.value })}
            error={showErrors && !hostValid ? "Hostname or IP address" : null}
          />
          <TextInput
            label="Target port"
            placeholder={portsValid ? String(parsePortRange(draft.ports)?.start) : "Same as public"}
            value={draft.targetPort}
            onChange={(event) => update({ targetPort: event.currentTarget.value })}
            error={showErrors && !targetPortValid ? "A single port" : null}
          />
        </Group>

        <Button type="button" variant="subtle" size="compact-sm" onClick={toggleAccess} aria-expanded={accessOpen} w="fit-content">
          Access and options
        </Button>
        <Collapse expanded={accessOpen}>
          <Stack gap="md">
            <RuleTagsInput
              label="Allowed IPs"
              emptyPlaceholder="Everyone"
              value={draft.ipAllowlist}
              onChange={(ipAllowlist) => update({ ipAllowlist })}
              parse={parseAddress}
            />
            <RuleTagsInput
              label="Blocked IPs"
              emptyPlaceholder="None"
              value={draft.ipBlocklist}
              onChange={(ipBlocklist) => update({ ipBlocklist })}
              parse={parseAddress}
            />
            <MultiSelect
              label="Allowed countries"
              placeholder={draft.allowedCountries.length === 0 ? "All" : undefined}
              data={countryOptions}
              value={draft.allowedCountries}
              onChange={(allowedCountries) => update({ allowedCountries })}
              searchable
              clearable
            />
            <MultiSelect
              label="Blocked countries"
              placeholder={draft.blockedCountries.length === 0 ? "None" : undefined}
              data={countryOptions}
              value={draft.blockedCountries}
              onChange={(blockedCountries) => update({ blockedCountries })}
              searchable
              clearable
            />
            {draft.protocol === "udp" ? null : (
              <Switch
                label="Send PROXY protocol v2 (TCP)"
                checked={draft.proxyProtocol}
                onChange={(event) => update({ proxyProtocol: event.currentTarget.checked })}
              />
            )}
          </Stack>
        </Collapse>

        <Button type="submit" loading={isSaving}>
          {item ? "Save Changes" : "Create Port"}
        </Button>
      </Stack>
    </form>
  );
}
