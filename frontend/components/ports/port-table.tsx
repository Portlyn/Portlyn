"use client";

import { ActionIcon, Badge, Group, Switch, Table, Text, Tooltip } from "@mantine/core";
import { IconEdit, IconTrash } from "@tabler/icons-react";

import { formatDateTime } from "@/lib/format";
import { formatBytes, formatPortRange, protocolLabel } from "@/lib/port-forwards";
import type { PortForward, PortForwardStatus } from "@/lib/types";

const stateColors: Record<PortForwardStatus["state"], string> = {
  listening: "success",
  pending: "warning",
  error: "danger",
  disabled: "gray"
};

export function PortTable({
  items,
  togglingID,
  onToggle,
  onEdit,
  onDelete
}: {
  items: PortForward[];
  togglingID: number | null;
  onToggle: (item: PortForward, enabled: boolean) => void;
  onEdit: (item: PortForward) => void;
  onDelete: (item: PortForward) => void;
}) {
  return (
    <Table.ScrollContainer minWidth={860}>
      <Table>
        <Table.Thead>
          <Table.Tr>
            <Table.Th>Name</Table.Th>
            <Table.Th>Public port</Table.Th>
            <Table.Th>Target</Table.Th>
            <Table.Th>Status</Table.Th>
            <Table.Th>Connections</Table.Th>
            <Table.Th>Denied</Table.Th>
            <Table.Th ta="right">Actions</Table.Th>
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {items.map((item) => (
            <Table.Tr key={item.id}>
              <Table.Td>
                <Group gap="sm" wrap="nowrap">
                  <Switch
                    aria-label={`Enable ${item.name}`}
                    checked={item.enabled}
                    disabled={togglingID === item.id}
                    onChange={(event) => onToggle(item, event.currentTarget.checked)}
                  />
                  <Text size="sm">{item.name}</Text>
                </Group>
              </Table.Td>
              <Table.Td>
                <Text size="sm" ff="monospace">
                  {formatPortRange(item.listen_port, item.port_count)}
                </Text>
                <Text size="xs" c="dimmed">
                  {protocolLabel(item.protocol)}
                </Text>
              </Table.Td>
              <Table.Td>
                <Text size="sm" ff="monospace">
                  {item.target_host.includes(":") ? `[${item.target_host}]` : item.target_host}:
                  {formatPortRange(item.target_port, item.port_count)}
                </Text>
                <Text size="xs" c="dimmed">
                  {item.node_id ? item.node_name || `Node ${item.node_id}` : "Hub"}
                </Text>
              </Table.Td>
              <Table.Td>
                <Badge color={stateColors[item.status.state]}>{item.status.state}</Badge>
                {item.status.error ? (
                  <Text size="xs" c="danger" mt={4}>
                    {item.status.error}
                  </Text>
                ) : null}
              </Table.Td>
              <Table.Td>
                <Text size="sm">
                  {item.status.active} / {item.status.total}
                </Text>
                <Text size="xs" c="dimmed">
                  {formatBytes(item.status.rx_bytes + item.status.tx_bytes)}
                </Text>
              </Table.Td>
              <Table.Td>
                {item.status.last_denied ? (
                  <Tooltip
                    label={`${item.status.last_denied.ip}: ${item.status.last_denied.reason}, ${formatDateTime(item.status.last_denied.at)}`}
                    withArrow
                  >
                    <Text size="sm" span>
                      {item.status.denied}
                    </Text>
                  </Tooltip>
                ) : (
                  <Text size="sm">{item.status.denied}</Text>
                )}
              </Table.Td>
              <Table.Td>
                <Group justify="flex-end" gap="xs" wrap="nowrap">
                  <ActionIcon variant="subtle" aria-label={`Edit ${item.name}`} onClick={() => onEdit(item)}>
                    <IconEdit size={16} />
                  </ActionIcon>
                  <ActionIcon variant="subtle" color="danger" aria-label={`Delete ${item.name}`} onClick={() => onDelete(item)}>
                    <IconTrash size={16} />
                  </ActionIcon>
                </Group>
              </Table.Td>
            </Table.Tr>
          ))}
        </Table.Tbody>
      </Table>
    </Table.ScrollContainer>
  );
}
