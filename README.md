# Harbor - Docker Container Manager

## Features
- Manage your containers, one by one, several at once or per Compose project
- Live container logs with search and download
- Execute commands inside your containers
- Manage your images
- One-click PostgreSQL, MySQL, Redis and WordPress
- Pull images, with progress
- Create containers from an image
- Analytics, with a week of CPU, memory, network and disk history and the biggest spikes
- See and remove volumes and networks
- Optional email alerts when a container crashes, runs out of memory, turns unhealthy or uses much more than normal (set up on the Alerts page)
- Jump anywhere with Ctrl+K
- Cleanup docker with prune

![containers](https://firebasestorage.googleapis.com/v0/b/portfolio-21d2a.appspot.com/o/harbor2.png?alt=media&token=ece6675e-df23-4bbc-a792-b29ef8094b84)
![images](https://firebasestorage.googleapis.com/v0/b/portfolio-21d2a.appspot.com/o/harbor3.png?alt=media&token=ece6675e-df23-4bbc-a792-b29ef8094b84)
![execute](https://firebasestorage.googleapis.com/v0/b/portfolio-21d2a.appspot.com/o/harbor1.png?alt=media&token=ece6675e-df23-4bbc-a792-b29ef8094b84)
![analytics](https://firebasestorage.googleapis.com/v0/b/portfolio-21d2a.appspot.com/o/harbor4.png?alt=media&token=ece6675e-df23-4bbc-a792-b29ef8094b84)


## .env
Create a .env in the root dir with

```json
SECRET_KEY="secretkey"
```

For the SECRET_KEY any value will do. This value will be used by the cookieStore.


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

### Run it
```
docker compose up -d
```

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
