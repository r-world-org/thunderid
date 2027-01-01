// Copyright 2027 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import resolveBrowserRuntimeUrl from '../resolveBrowserRuntimeUrl';

const internal = 'https://localhost:8090';
const publicUrl = 'https://auth.example.test';
const trusted = {hostname: 'auth.example.test', port: 443, http_only: false, public_url: publicUrl};
const config = {
  trusted_issuer: trusted,
  runtime_gateway_alias: {gateway_url: internal, browser_url: publicUrl},
};

describe('resolveBrowserRuntimeUrl', () => {
  it('uses the exact configured alias, preserving the original registration', () => {
    const registration = {baseUrl: internal + '/'};
    expect(resolveBrowserRuntimeUrl(registration.baseUrl, config)).toBe(publicUrl);
    expect(registration.baseUrl).toBe(internal + '/');
  });

  it('retains the original URL when no alias exists or the gateway differs', () => {
    expect(resolveBrowserRuntimeUrl(internal + '/', {})).toBe(internal);
    expect(resolveBrowserRuntimeUrl('https://localhost:8091', config)).toBe('https://localhost:8091');
    expect(resolveBrowserRuntimeUrl(undefined, config)).toBeUndefined();
  });

  it.each([
    'http://auth.example.test',
    'https://other.example.test',
    'https://auth.example.test/path',
    'https://user@auth.example.test',
    'https://auth.example.test?redirect=1',
    'https://auth.example.test#fragment',
  ])('refuses an unsafe or different origin: %s', (browserUrl) => {
    expect(
      resolveBrowserRuntimeUrl(internal, {
        ...config,
        runtime_gateway_alias: {gateway_url: internal, browser_url: browserUrl},
      }),
    ).toBe(internal);
  });

  it('normalizes an explicitly configured default HTTPS port', () => {
    expect(
      resolveBrowserRuntimeUrl(internal, {
        ...config,
        runtime_gateway_alias: {gateway_url: internal, browser_url: publicUrl + ':443'},
      }),
    ).toBe(publicUrl);
  });

  it('requires an explicitly configured non-generic trusted issuer', () => {
    expect(resolveBrowserRuntimeUrl(internal, {runtime_gateway_alias: config.runtime_gateway_alias})).toBe(internal);
    expect(resolveBrowserRuntimeUrl(internal, {...config, trusted_issuer: {...trusted, type: 'generic'}})).toBe(
      internal,
    );
  });
});
