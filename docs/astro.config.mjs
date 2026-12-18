import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import mermaid from 'astro-mermaid';

export default defineConfig({
  site: 'https://YoizenSA.github.io',
  base: '/dev-ai-workflow/',
  output: 'static',
  locales: {
    root: { label: 'Español', lang: 'es' },
  },
  integrations: [
    mermaid({
      theme: 'neutral',
      autoTheme: true,
    }),
    starlight({
      title: 'ywai — Documentación',
      sidebar: [
        { label: 'Inicio', slug: '' },
        { label: 'Primeros pasos', slug: 'getting-started' },
        { label: 'CLI', slug: 'cli' },
        {
          label: 'Herramientas',
          items: [
            { label: 'Memories', slug: 'memories' },
            { label: 'MCP', slug: 'mcp' },
            { label: 'Azure DevOps', slug: 'ado' },
            { label: 'Skills', slug: 'skills' },
            { label: 'Skills Reference', slug: 'skills/reference' },
          ],
        },
        {
          label: 'Personalizar',
          items: [
            { label: 'Escribir Skills', slug: 'guides/writing-skills' },
          ],
        },
        {
          label: 'Agentes',
          items: [
            { label: 'Visión general', slug: 'agents' },
            { label: 'Reviewer', slug: 'agents/reviewer' },
          ],
        },
        {
          label: 'Configuración',
          items: [
            { label: 'Configuración', slug: 'configuration' },
          ],
        },
      ],
    }),
  ],
});
