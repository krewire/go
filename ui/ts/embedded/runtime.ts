export * from "./effects.ts";

export type EffectFn = () => void;

const effectStack: EffectFn[] = [];
const queuedEffects = new Set<EffectFn>();
let pendingFlush = false;

function scheduleEffect(fn: EffectFn): void {
  queuedEffects.add(fn);
  if (!pendingFlush) {
    pendingFlush = true;
    queueMicrotask(() => {
      pendingFlush = false;
      const list = Array.from(queuedEffects);
      queuedEffects.clear();
      for (const effect of list) {
        effect();
      }
    });
  }
}

export function createEffect(fn: EffectFn): void {
  const runner: EffectFn = () => {
    if (effectStack.includes(runner)) return;
    try {
      effectStack.push(runner);
      fn();
    } finally {
      effectStack.pop();
    }
  };
  runner();
}

export function createSignal<T>(initial: T): [() => T, (next: T) => void] {
  let value = initial;
  const subscribers = new Set<EffectFn>();

  const get = (): T => {
    const active = effectStack[effectStack.length - 1];
    if (active) subscribers.add(active);
    return value;
  };

  const set = (next: T): void => {
    if (Object.is(value, next)) return;
    value = next;
    for (const sub of subscribers) {
      scheduleEffect(sub);
    }
  };

  return [get, set];
}

export function reactive<T extends Record<string, unknown>>(target: T): T {
  const deps = new Map<PropertyKey, Set<EffectFn>>();
  return new Proxy(target, {
    get(obj, prop, receiver) {
      const active = effectStack[effectStack.length - 1];
      if (active) {
        let bucket = deps.get(prop);
        if (!bucket) {
          bucket = new Set();
          deps.set(prop, bucket);
        }
        bucket.add(active);
      }
      return Reflect.get(obj, prop, receiver);
    },
    set(obj, prop, value, receiver) {
      const prev = Reflect.get(obj, prop, receiver);
      const ok = Reflect.set(obj, prop, value, receiver);
      if (ok && !Object.is(prev, value)) {
        const bucket = deps.get(prop);
        if (bucket) {
          for (const sub of bucket) scheduleEffect(sub);
        }
      }
      return ok;
    },
  });
}

export type BehaviorName = "toggle" | "tabs" | "modal" | "dropdown" | "toast" | "theme" | "fx";

export function compileRuntimeBanner(prefix = "kui-", behaviors: BehaviorName[] = ["toggle", "tabs", "modal", "theme", "fx"]): string {
  const list = [...new Set(behaviors)].sort().join(",");
  return `/* @krewire/ui/runtime prefix=${prefix} behaviors=${list} */`;
}
