---
title: Device certificates
description: Let phones and computers in with a client certificate, next to the sign-in or without one.
sidebar:
  order: 6
---

A device certificate (client certificate, mTLS) is a file that is installed on a phone or computer. The browser or app shows it while it connects. That also works for apps that cannot open a sign-in page, for example Home Assistant and Immich.

## Turn it on

Open a service or a service group, edit **Access** and choose one of these:

- **Who gets in**: devices with a certificate. Nobody signs in.
- **Device certificate**: needed as well. Visitors need the certificate and sign in.
- **Device certificate**: replaces the sign-in. Devices with a certificate get in directly, everybody else signs in.

Browsers are only asked for a certificate on hosts that have such a service. Access rules that let visitors in without a sign-in also work without a certificate. A shared link replaces the sign-in, but not a certificate that is needed as well.

## Make a certificate

Under **Access**, **Device certificates**, create one and give it a name. The password for the file is shown once.

- **iPhone and iPad**: scan the code with the camera, open the link in Safari and allow the download. Then open Settings, **Profile Downloaded**, and install it with the password. Safari uses it. Apps only do if they support client certificates and import the file themselves.
- **Android**: scan the code, open the downloaded file and enter the password. If the file does not open, install it under Settings, Security, **Install a certificate**, **VPN and app user certificate**.
- **Windows and macOS**: download the file and open it.
- **Firefox**: Settings, Privacy and Security, **View Certificates**, **Your Certificates**, **Import**.

The link works for one hour. Close the browser completely after the installation if it does not ask for the certificate.

A certificate can belong to a person. Services that only let some people or groups in need that, and the app behind the service gets the email address of that person. The certificate stops working when the person is deactivated or deleted.

**Revoke** takes effect with the next request, on every hub that uses the same database.

## Use your own authority

The hub makes its own authority with the first certificate. To use another one, add its certificate under **Authorities**. With the private key the hub also signs new certificates with it, without the key it only accepts what the authority signed. Such a certificate appears in the list when it is used for the first time and can be revoked there. The hub does not read revocation lists of other authorities.

Removing an authority revokes all certificates it signed.

## Behind another proxy

Cloudflare, nginx or a load balancer that ends TLS in front of Portlyn keeps the certificate. Services that need one refuse such requests, and the service page says so. Let the proxy pass the encrypted connection through, or point the host name directly at the hub.

## Fingerprint for the app

The app behind a service gets the SHA-256 fingerprint of the certificate in the header `X-Portlyn-Client-Cert-SHA256`. `REQUEST_CLIENT_CERT=true` asks for a certificate on every host and passes on the fingerprint. By itself it does not check who signed the certificate.
