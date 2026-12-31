---
title: Single sign-on
description: Sign in with Google, Microsoft, GitHub or your own identity provider.
---

Providers are set up in the dashboard under Settings, Single sign-on. There can be several, each gets its own button on the sign-in page.

There are presets for Google, Microsoft Entra ID, GitHub, Authentik, Authelia, Keycloak, Pocket ID, Zitadel and Kanidm. "Other" takes any provider with OpenID Connect discovery.

## Add a provider

1. Choose New provider and pick the preset.
2. Copy the redirect address and create a client at the provider with it. It ends with `/oidc/callback` and is the same for all providers.
3. Enter the client ID and the client secret.
4. Save. Portlyn reads the discovery document and says what is wrong if it cannot.
5. Choose Test sign-in. You sign in once and see the claims and what would happen: which account, role and groups. No account is changed.

Turn on "Is in my own network" when the provider has a private address. Its certificate has to be trusted by the hub.

| Provider | Address |
| --- | --- |
| Microsoft Entra ID | The directory ID of your tenant. Sign-in for all tenants (`common`) is not supported |
| Authentik | Address and the slug of the application |
| Keycloak | Address and the realm |
| Kanidm | Address, the client ID is the name of the OAuth2 client |
| Others | The address of the provider, or the issuer from its discovery document |

For groups, Authelia, Pocket ID and Kanidm need the scope `groups` allowed for the client. Keycloak sends realm roles without further setup. Entra ID needs a groups claim in the token configuration and sends object IDs.

## Who gets an account

- **Nobody new**: only existing accounts can sign in.
- **People with certain email addresses**: new accounts for the domains you list. Accounts that came through the provider are refused when their domain is no longer listed. Accounts that their owners connected themselves are not affected.
- **Everybody the provider lets in**: for Google and GitHub that is anyone with an account there.

New accounts can wait for approval. They show up under Users as waiting and on the overview.

An existing account is connected at the first sign-in when the provider confirms its email address and "Connect to existing accounts with the same email" is on. Leave that off when people can register at the provider with any address, somebody could take over the account of an admin. Without it the owner connects the account under Account and security. Entra ID does not confirm addresses, so accounts are connected by their owners there.

## Groups and admins

Run a test first, then the form offers the values that came back. Each value can put people into a Portlyn group or make them admins. This is checked at every sign-in: groups that a provider gave are taken back when the value is gone, groups given by hand stay. Once a value makes admins, the provider also takes the role away. The last admin always stays.

GitHub sends organisations as `acme` and teams as `acme/ops`.

## Services

A service can be limited to single sign-on under Who gets in, and to certain providers when there are several. What counts is how somebody signed in this time, not whether the account is connected. API tokens are refused.

## Environment variables

`OIDC_ENABLED`, `OIDC_ISSUER_URL`, `OIDC_CLIENT_ID` and the other `OIDC_` variables create the first provider when the database is new. After that the dashboard decides. `OIDC_MANAGE_ROLES=false` and `OIDC_ALLOW_PRIVATE_ISSUER=true` always apply, to all providers.
