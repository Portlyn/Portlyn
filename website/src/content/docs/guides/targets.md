---
title: Several targets and sleeping machines
description: Let another machine take over when one fails, and wake machines that are asleep.
sidebar:
  order: 5
---

## Several targets

Open the service, then the menu next to **Edit** under **Target**, and choose **Add target**. Every target has its own address and its own node. A service has up to 10.

Visitors get the first target in the list that answers. When it stops answering, the next one takes over, and when it is back, visitors return to it. Move a target up or down in its menu to change the order.

- A request that could not be delivered goes to the next target.
- A request that may have reached a target is only repeated when that is safe, as for loading a page. A form that was already sent is not sent twice.

**Use all at once** spreads visitors over all targets that answer. A cookie keeps each visitor on one target, so that logins in the app last.

## Health check

**Health check** in the same menu sets the path, the expected status and the interval. Without a path Portlyn asks for the address of the target, and without a status everything below 500 counts as healthy. Checks run every 30 seconds unless you choose a longer interval.

## Wake on LAN

Enter the MAC address of a machine in **Edit**, or let Portlyn find it while the machine is running. Wake on LAN has to be switched on in the BIOS and in the operating system of that machine.

When somebody opens the service and no target answers, Portlyn sends the wake-up packet and shows a waiting page. The page opens the service as soon as the machine answers, and gives up after five minutes. Other clients get status 503 with `Retry-After`. Only visitors who may open the service wake the machine, and there is at most one packet per minute.

The packet does not leave its network, so the hub or one of the nodes has to be in the same network as the machine. A hub in Docker only reaches the LAN with host networking. The node agent has to be up to date, older ones cannot send the packet.

A machine that is on but refuses the connection counts as a failed service, not as a sleeping one.

**Wake** on the service page sends the packet right away.
