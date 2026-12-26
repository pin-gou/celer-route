export default {
  docs: [
    'intro',
    {
      type: 'category',
      label: '入门',
      collapsed: false,
      items: [
        'deployment/binary',
        'deployment/sqlite',
        'deployment/postgres',
        'features/data-storage',
      ],
    },
    {
      type: 'category',
      label: '功能',
      items: [
        'features/routing',
        'features/routing-example',
        'features/dashboard-auth',
        'features/provider-cooldown',
        'features/rtk',
        'features/team-workspace',
        'features/team-billing',
        'features/team-alerts',
        'features/notifications',
        'features/notification-channels',
        'features/reconciliation-automation',
        'features/member-troubleshooting',
      ],
    },
    {
      type: 'category',
      label: '安全与资产防护',
      items: [
        'features/encryption',
        'features/provider-key-rotation',
        'features/member-security',
        'features/unsafe-team-keys',
        'features/mcp-ssrf',
        'features/audit-logs',
      ],
    },
    {
      type: 'category',
      label: 'AI 客户端接入',
      items: ['clients/agent-setup'],
    },
    {
      type: 'category',
      label: '提供商接入',
      items: ['providers/supported-providers', 'providers/recommended-providers', 'providers/provider-detail'],
    },
  ],
};