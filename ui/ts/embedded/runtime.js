export * from "./effects.js";
const effectStack = [];
const queuedEffects = new Set();
let pendingFlush = false;
function scheduleEffect(fn) {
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
export function createEffect(fn) {
    const runner = () => {
        if (effectStack.includes(runner))
            return;
        try {
            effectStack.push(runner);
            fn();
        }
        finally {
            effectStack.pop();
        }
    };
    runner();
}
export function createSignal(initial) {
    let value = initial;
    const subscribers = new Set();
    const get = () => {
        const active = effectStack[effectStack.length - 1];
        if (active)
            subscribers.add(active);
        return value;
    };
    const set = (next) => {
        if (Object.is(value, next))
            return;
        value = next;
        for (const sub of subscribers) {
            scheduleEffect(sub);
        }
    };
    return [get, set];
}
export function reactive(target) {
    const deps = new Map();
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
                    for (const sub of bucket)
                        scheduleEffect(sub);
                }
            }
            return ok;
        },
    });
}
export function compileRuntimeBanner(prefix = "kui-", behaviors = ["toggle", "tabs", "modal", "theme", "fx"]) {
    const list = [...new Set(behaviors)].sort().join(",");
    return `/* @krewire/ui-runtime prefix=${prefix} behaviors=${list} */`;
}
//# sourceMappingURL=index.js.map