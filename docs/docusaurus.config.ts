import { themes as prismThemes } from 'prism-react-renderer';
import type { Config } from '@docusaurus/types';
import type * as Preset from '@docusaurus/preset-classic';

const config: Config = {
  title: 'Wago',
  tagline: 'Lightweight WhatsApp API gateway written in Go',
  favicon: 'img/favicon.png',

  headTags: [
    {
      tagName: 'meta',
      attributes: {
        name: 'google-site-verification',
        content: 'xxx',
      },
    },
  ],

  future: {
    v4: true,
  },

  markdown: {
    format: 'detect',
    hooks: {
      onBrokenMarkdownLinks: 'warn',
    },
  },

  url: 'https://fiandev.github.io',
  baseUrl: '/wago/',

  organizationName: 'fiandev',
  projectName: 'wago',

  onBrokenLinks: 'throw',

  i18n: {
    defaultLocale: 'en',
    locales: ['en'],
  },

  themes: [
    [
      require.resolve('@easyops-cn/docusaurus-search-local'),
      {
        hashed: true,
        indexBlog: false,
        indexPages: true,
        highlightSearchTermsOnTargetPage: true,
      },
    ],
  ],

  presets: [
    [
      'classic',
      {
        docs: {
          sidebarPath: './sidebars.ts',
          editUrl: 'https://github.com/fiandev/wago/tree/main/docs/',
        },
        sitemap: {
          changefreq: 'weekly',
          priority: 0.5,
        },
        blog: false,
        theme: {
          customCss: './src/css/custom.css',
        },
      } satisfies Preset.Options,
    ],
  ],

  themeConfig: {
    image: 'https://fiandev.github.io/wago/img/banner.webp',
    colorMode: {
      respectPrefersColorScheme: true,
    },
    navbar: {
      title: 'Wago',
      logo: {
        alt: 'Wago Logo',
        src: 'https://fiandev.github.io/wago/img/logo.png',
      },
      items: [
        {
          type: 'docSidebar',
          sidebarId: 'tutorialSidebar',
          position: 'left',
          label: 'Documentation',
        },
        {
          to: '/docs/api/sessions',
          label: 'API',
          position: 'left',
        },
        {
          to: '/docs/api/webhooks',
          label: 'Webhooks',
          position: 'left',
        },
        {
          to: '/docs/api/health',
          label: 'Health',
          position: 'left',
        },
        {
          href: 'https://fiandev.github.io/wago/llms.txt',
          label: 'llms.txt',
          position: 'right',
        },
        {
          href: 'https://github.com/fiandev/wago',
          label: 'GitHub',
          position: 'right',
        },
      ],
    },
    footer: {
      style: 'dark',
      links: [
        {
          title: 'Docs',
          items: [
            { label: 'Introduction', to: '/' },
            { label: 'Installation', to: '/docs/installation' },
            { label: 'Getting Started', to: '/docs/getting-started' },
            { label: 'Authentication', to: '/docs/authentication' },
            { label: 'Dashboard', to: '/docs/dashboard' },
          ],
        },
        {
          title: 'API',
          items: [
            { label: 'Sessions', to: '/docs/api/sessions' },
            { label: 'Messages', to: '/docs/api/messages' },
            { label: 'Groups', to: '/docs/api/groups' },
            { label: 'Contacts', to: '/docs/api/contacts' },
            { label: 'Media', to: '/docs/api/media' },
            { label: 'Calls', to: '/docs/api/calls' },
          ],
        },
        {
          title: 'Runtime',
          items: [
            { label: 'Webhooks', to: '/docs/api/webhooks' },
            { label: 'Health & Metrics', to: '/docs/api/health' },
            { label: 'Presence', to: '/docs/api/presence' },
            { label: 'Privacy', to: '/docs/api/privacy' },
            { label: 'NATS', to: '/docs/api/nats' },
            { label: 'Operations', to: '/docs/api/operations' },
          ],
        },
        {
          title: 'More',
          items: [
            { label: 'GitHub', href: 'https://github.com/fiandev/wago' },
            { label: 'Docs source', href: 'https://github.com/fiandev/wago/tree/main/docs' },
            { label: 'Releases', href: 'https://github.com/fiandev/wago/releases' },
            { label: 'Issues', href: 'https://github.com/fiandev/wago/issues' },
            { label: 'llms.txt', href: 'https://fiandev.github.io/wago/llms.txt' },
            { label: 'llms-full.txt', href: 'https://fiandev.github.io/wago/llms-full.txt' },
          ],
        },
      ],
      copyright: `Copyright © ${new Date().getFullYear()} Wago. Built with Docusaurus.`,
    },
    prism: {
      theme: prismThemes.github,
      darkTheme: prismThemes.dracula,
      additionalLanguages: ['bash', 'json'],
    },
  } satisfies Preset.ThemeConfig,
};

export default config;
