// Copyright 2027 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {ProductConfig} from '../Config/types';

function httpsOrigin(value: string | undefined): string | undefined {
  if (!value) return undefined;
  try {
    const url = new URL(value);
    return /^https:\/\/[A-Za-z0-9.-]+(?::[0-9]+)?\/?$/.test(value) &&
      url.protocol === 'https:' &&
      !url.username &&
      !url.password &&
      url.pathname === '/' &&
      !url.search &&
      !url.hash
      ? url.origin
      : undefined;
  } catch {
    return undefined;
  }
}

/**
 * Resolves a registered gateway for browser consumers without changing its server-side address.
 * An alias is opt-in, matches exactly one HTTPS gateway origin, and may only point at
 * the configured ThunderID trusted issuer's explicit HTTPS public origin.
 *
 * @public
 */
export default function resolveBrowserRuntimeUrl(
  baseUrl: string | undefined,
  config: Pick<ProductConfig, 'runtime_gateway_alias' | 'trusted_issuer'>,
): string | undefined {
  if (!baseUrl) return undefined;
  const original = baseUrl.replace(/\/+$/, '');
  const alias = config.runtime_gateway_alias;
  if (!alias || config.trusted_issuer?.type === 'generic') return original;

  const gateway = httpsOrigin(alias.gateway_url);
  const browser = httpsOrigin(alias.browser_url);
  const issuer = httpsOrigin(config.trusted_issuer?.public_url);
  return gateway && browser && browser === issuer && httpsOrigin(baseUrl) === gateway ? browser : original;
}
