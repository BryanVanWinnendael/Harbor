# Harbor - Docker Container Manager

A dashboard for the Docker containers on your own server, in light, dark or black.

![Containers](docs/screenshots/containers.webp)

## Features

### Containers
- Start, stop, restart, pause, recreate and remove containers, one by one or several at once
- Compose projects are grouped, with buttons to start, restart or stop all of it
- Open published ports with one click
- Live CPU, memory, network and disk use
- Live logs with search and download
- Graphs and logs of the last hour, day or week, or of an exact period
- Run commands inside a container

![Container with graphs and logs](docs/screenshots/container.webp)
![Terminal](docs/screenshots/terminal.webp)

### Analytics
- A week of CPU, memory, network and disk history, also for the time you were asleep
- Which containers used the most at the peak, or at any moment you point at
- The biggest spikes, each with a link to the graphs and logs of that moment
- What may have caused a spike: the busiest endpoints, response times, errors and programs

![Analytics](docs/screenshots/analytics.webp)

### Email alerts
Optional, and set up on the Alerts page with your own mail server.
- When a container crashes, runs out of memory or turns unhealthy
- When a container uses at least twice its normal CPU, memory, network or disk for 5 minutes (a separate checkbox)

![Alerts](docs/screenshots/alerts.webp)

### New apps
PostgreSQL, MySQL, Redis and WordPress in one click. The data is kept in a volume, and only the Docker host itself can connect unless you choose otherwise.

![New app](docs/screenshots/newapp.webp)

### Images
- Pull images, with progress
- Create a container from an image, see which containers use it, or remove it

![Images](docs/screenshots/images.webp)

### Volumes and networks
See their size and what uses them, and remove the ones you no longer need.

![Volumes and networks](docs/screenshots/storage.webp)

### Environment
Every container's variables in one place. Passwords and other secrets stay hidden until you reveal them.

![Environment](docs/screenshots/environment.webp)

### And more
- Jump to any page or container, or stop and restart one, with Ctrl+K
- Clean up unused containers, images, volumes and networks
- Works on your phone, with a menu that slides in
- After 5 failed logins, an address has to wait 15 minutes
- Traefik limits how many requests one visitor can send

![Command palette](docs/screenshots/palette.webp)

| Light | Black |
| --- | --- |
| ![Light theme](docs/screenshots/light.webp) | ![Black theme](docs/screenshots/black.webp) |

<img src="docs/screenshots/mobile.webp" alt="Analytics on a phone" width="260"> <img src="docs/screenshots/mobile-menu.webp" alt="The menu on a phone" width="260">

## .env
Copy the example in the root dir, and fill in both values

```
cp .env.example .env
```

The SECRET_KEY signs the login cookies. Whoever knows it can log in without the password and control the whole server, so use a long random value, like the output of `openssl rand -hex 32`.

The HARBOR_DOMAIN is the domain Harbor opens on. It is only used with docker.


## Authentication
When using Harbor for the first time the default login will be:
```json
user: admin
password: admin
```
After the first login a promt will show to change the password.

## Run with docker

### Requirements
- [Docker](https://docs.docker.com/)
- [Docker Compose](https://docs.docker.com/compose/install/)
- A running [Traefik](https://doc.traefik.io/traefik/) with an entrypoint called `https` that has a certificate resolver, and an external Docker network called `traefik`
- A domain that points to your server

### Run it
```
docker compose up -d
```

Harbor then opens on `https://` and your HARBOR_DOMAIN. Log in right away to change the default password.

## Run without docker

### Requirements
- [Go](https://go.dev/doc/install)


#### Install dependencies
``` bash
make get-install-air
```

``` bash
make go-install-templ
```

``` bash
make get-install-tailwindcss ## Installs the tailwindcss-linux-x64 cli
or
make get-install-tailwindcss-arm ## Installs the tailwindcss-linux-arm64 cli
```

### Windows/Linux/MacOS
In the .air.toml file change the "./tmp/main" to "./tmp/main.exe" for windows, for Linux and MacOS no changes have to be made.

### Run it
``` bash
air
```

## Making changes

### Tailwind CSS
When making changes to the code with tailwind make sure to run.
```bash
./tailwindcss -i css/input.css -o css/output.css --watch
```

## Releasing
Push a branch named after the new version, made from an up-to-date main:
```bash
git switch -c release/1.2.0
git push -u origin release/1.2.0
```
GitHub then builds the Docker image and creates the tag and release `v1.2.0`.
