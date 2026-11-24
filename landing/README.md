# Krewire Cloud Landing Page (`apps/landing`)

Static, zero-JavaScript landing page application for Krewire Cloud, deployed as
its own nginx container and routed by the host edge.

- Public domain: `https://cloud.krewire.com/`

## Layout

```text
apps/landing/
├── Dockerfile                    # container image
├── compose.yaml                  # landing-cloud :8095 (loopback only)
├── shared/landing.css            # design-system styles
├── index.html                    # Cloud landing copy
└── nginx/
    ├── container.conf            # nginx config inside landing image
    └── cloud.krewire.com.conf    # host edge config (canonical source)
```

## Deploy

```bash
docker compose -f apps/landing/compose.yaml up -d --build
```
