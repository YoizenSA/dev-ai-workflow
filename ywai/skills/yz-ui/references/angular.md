# Angular norms for Yoizen frontends

Read this only on an Angular project. The design rules live in `SKILL.md`; this file covers the framework.

## Version and components

Yoizen frontends are **Angular** (standalone components) — **never React/JSX**.

**MANDATORY: latest stable Angular major.** Check `ng version` / `package.json`; if behind, upgrading is part of the work — one major at a time, per `https://angular.dev/update-guide`. Run bare `ng update` first to see everything updatable, and bump the Angular packages **together with their peers** (`@angular/cdk`/Material, `lucide-angular`, …) in the same major step — `ng update @angular/core @angular/cli` alone leaves peers on the old major (peer-dep conflicts). **Never `--force`** (it installs incompatible peers). Commit before each major; `ng update` runs migration schematics, so review the diff and run the app after each step. New code uses zoneless change detection, signals (`input()`/`output()`/`computed()`), and native control flow (`@if`/`@for`/`@defer`). Never `*ngIf`/`*ngFor`, `@Input()`/`@Output()` decorators, or NgModules.

## Lucide icons

```ts
import { LucideAngularModule, Search } from 'lucide-angular';
@Component({ imports: [LucideAngularModule], template: `<lucide-icon [img]="SearchIcon" [size]="20" />` })
export class MyComponent { protected readonly SearchIcon = Search; }
```

## Performance

- **Change detection**: `ChangeDetectionStrategy.OnPush` on every component, zoneless app. Derive view state with `computed()`; don't recompute in the template.
- **Lists**: `@for` **must** declare `track` (stable id) so rows aren't re-created.
- **Routing**: lazy-load feature routes with `loadComponent`; defer heavy/below-the-fold blocks with `@defer`.
- **Data at scale**: paginate + filter **server-side** for growing lists; **debounce** search (~300ms) before querying.
