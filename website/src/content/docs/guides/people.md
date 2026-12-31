---
title: People and access
description: Invite somebody, choose what they can open, and answer requests for access.
sidebar:
  order: 3
---

## Invite somebody

**Access**, **Users**, **Invite**. Enter a name or an email and choose the role, the groups and the services. You get a link and a QR code to pass on. With an email server in the settings the link is mailed as well.

The person sets a password or a passkey and lands on the page with their services. If you entered an email, the account gets exactly that address.

Without an email the person chooses one, and nobody checks it. Single sign-on therefore does not take over such an account until an admin sets another address for it. The person can still connect a provider under **Account and security**.

- A link works once and ends after 7 days, or after the time you choose.
- **Send again** makes a new link, the old one stops working. **Withdraw** ends the invitation.
- The hub only stores a hash of the link. It cannot show the link a second time.

### With single sign-on

If you entered an email, the person can also accept with a [sign-in provider](/guides/single-sign-on/). It has to confirm the email, and **Connect to existing accounts with the same email** has to be on for it. The invitation then counts as approval, even when the provider lets nobody new in. Only its list of domains still applies.

While passwords are turned off, this is the only way to accept, so an invitation needs an email and such a provider.

## Who gets into a service

Under **Who gets in**, choose **Only some people or groups**. It takes roles, groups and single people. A service that follows its service group can name more people on top.

The page of a user lists all services with the reason why this person gets in, and a switch for direct access. It has no switch where direct access makes no difference, for example when everyone with an account gets in.

An API token never counts as the person who made it, neither for groups nor for direct access.

## Requests for access

Somebody who is signed in but not let in sees **Ask for access**. The request shows up in **Needs attention** on the overview, where you allow or refuse it. Allowing gives direct access to this one service.

A person can have five open requests. After a refusal they can ask for the same service again after a week.

## When somebody leaves

Deleting or deactivating a user ends their sessions, open connections such as WebSockets, the API tokens they made and the invitations they sent. With several hubs, open connections on the other hubs end within 15 seconds. An admin who becomes a viewer loses their admin API tokens and their invitations.
