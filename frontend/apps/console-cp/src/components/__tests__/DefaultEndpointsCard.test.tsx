// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import DefaultEndpointsCard from '../DefaultEndpointsCard';

let mockRuntimes: {id: string; name: string; baseUrl: string; isDefault?: boolean}[] = [];
vi.mock('@thunderid/configure-gateways', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-gateways')>()),
  useRuntimeManagement: () => ({runtimes: mockRuntimes}),
}));

const writeText = vi.fn().mockResolvedValue(undefined);

describe('DefaultEndpointsCard', () => {
  beforeEach(() => {
    writeText.mockClear();
    Object.defineProperty(navigator, 'clipboard', {value: {writeText}, configurable: true});
    mockRuntimes = [
      {id: 'g2', name: 'staging', baseUrl: 'https://localhost:8096'},
      {id: 'g1', name: 'dp', baseUrl: 'https://localhost:8090/', isDefault: true},
    ];
  });

  it("names the default runtime's endpoints, without a trailing slash", () => {
    render(<DefaultEndpointsCard />);

    expect(screen.getByText('dp')).toBeInTheDocument();
    expect(screen.getByTestId('organization-endpoint-api')).toHaveTextContent('https://localhost:8090');
    expect(screen.getByTestId('organization-endpoint-mcp')).toHaveTextContent('https://localhost:8090/mcp');
    expect(screen.getByTestId('organization-endpoint-token')).toHaveTextContent('https://localhost:8090/oauth2/token');
    expect(screen.queryByText(/8096/)).not.toBeInTheDocument();
  });

  it('does not advertise private MCP and health paths for a browser alias', async () => {
    const previous = window.__THUNDERID_RUNTIME_CONFIG__;
    window.__THUNDERID_RUNTIME_CONFIG__ = {
      brand: {
        product_name: 'ThunderID',
        favicon: {light: 'assets/images/favicon.ico', dark: 'assets/images/favicon-inverted.ico'},
      },
      client: {base: '/console', client_id: 'CP_CONSOLE'},
      trusted_issuer: {
        public_url: 'https://auth.example.test',
        hostname: 'auth.example.test',
        port: 443,
        http_only: false,
      },
      runtime_gateway_alias: {gateway_url: 'https://localhost:8090', browser_url: 'https://auth.example.test'},
    };
    try {
      render(<DefaultEndpointsCard />);

      expect(screen.getByTestId('organization-endpoint-api')).toHaveTextContent('https://auth.example.test');
      expect(screen.getByTestId('organization-endpoint-token')).toHaveTextContent(
        'https://auth.example.test/oauth2/token',
      );
      expect(screen.queryByTestId('organization-endpoint-mcp')).not.toBeInTheDocument();
      expect(screen.queryByTestId('organization-endpoint-health')).not.toBeInTheDocument();
      await userEvent.click(screen.getByRole('button', {name: 'Copy JWKS'}));
      expect(writeText).toHaveBeenCalledWith('https://auth.example.test/oauth2/jwks');
      expect(mockRuntimes[1].baseUrl).toBe('https://localhost:8090/');
    } finally {
      window.__THUNDERID_RUNTIME_CONFIG__ = previous;
    }
  });

  it('copies an endpoint, and opens it in a new tab', async () => {
    render(<DefaultEndpointsCard />);

    await userEvent.click(screen.getByRole('button', {name: 'Copy MCP server'}));
    expect(writeText).toHaveBeenCalledWith('https://localhost:8090/mcp');
    const open = screen.getByRole('link', {name: 'Open MCP server'});
    expect(open).toHaveAttribute('href', 'https://localhost:8090/mcp');
    expect(open).toHaveAttribute('target', '_blank');
  });

  it('shows nothing until a runtime is known', () => {
    mockRuntimes = [];
    render(<DefaultEndpointsCard />);

    expect(screen.queryByTestId('organization-endpoints')).not.toBeInTheDocument();
  });

  it('has no Open for the token and authorization endpoints, which a tab cannot show', () => {
    render(<DefaultEndpointsCard />);

    expect(screen.queryByRole('link', {name: 'Open Token endpoint'})).not.toBeInTheDocument();
    expect(screen.queryByRole('link', {name: 'Open Authorization endpoint'})).not.toBeInTheDocument();
    expect(screen.getByRole('link', {name: 'Open JWKS'})).toHaveAttribute('href', 'https://localhost:8090/oauth2/jwks');
  });

  it('shows nothing when no runtime is marked the default', () => {
    mockRuntimes = [{id: 'g2', name: 'staging', baseUrl: 'https://localhost:8096'}];
    render(<DefaultEndpointsCard />);

    expect(screen.queryByTestId('organization-endpoints')).not.toBeInTheDocument();
  });
});
