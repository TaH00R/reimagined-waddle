# Reimagined Waddle

An interactive atlas of aquatic animals, built from open scientific records, that can turn a licensed photograph into a 3D model on your own graphics card.

**[Try the read-only site](https://tah00r.github.io/reimagined-waddle/)**. Building new models needs the full version below.

![Scrolling from the surface to the midnight zone as animals appear with their names and depths](docs/media/dive.gif)

- **The dive.** The home page is an ocean. As you scroll down, animals drift past at the depth where they are typically recorded, tinted by the water around them.
- **Catalogue.** Marine species from WoRMS and OBIS, freshwater species from GBIF, with Wikimedia Commons, Wikipedia and Wikidata. Every fact, photo and model keeps its source, licence and retrieval date. Missing values are shown as unknown.
- **Reconstruction.** One photo in, one textured GLB out, using TripoSR. Jobs are durable, cancellable and cached, and the page shows the stage that is really running.
- **Honest labels.** A generated model is marked “AI reconstruction” everywhere. Nobody has checked its anatomy.

[docs/ROADMAP.md](docs/ROADMAP.md) says what is finished and what is not. [docs/BENCHMARK.md](docs/BENCHMARK.md) has measured speed, memory and quality.

## See it

**From one photo to a 3D model.** A real job on an RTX 4050 laptop card, at its real speed.

![Pressing the button on the Greenland shark page, the job's stages passing, and the finished model turning](docs/media/build.gif)

| Sunlight zone | Twilight zone | Midnight zone |
| --- | --- | --- |
| ![Sea turtle and stingray in bright water](docs/media/sunlight.jpg) | ![Greenland shark in dim blue water](docs/media/twilight.jpg) | ![Vampire squid in near darkness](docs/media/midnight.jpg) |

| Species page | Freshwater animals | Phone |
| --- | --- | --- |
| ![Blue shark page with its 3D model](docs/media/species.jpg) | ![Species list filtered to fresh water](docs/media/freshwater.jpg) | <img src="docs/media/mobile.jpg" alt="The dive on a phone" width="220"> |

The photos in these pictures belong to their authors: see the [picture credits](docs/media/CREDITS.md). `make demo` captures everything here again from a running site.

## Run it

You need Docker, Go 1.27+, Node 22+, [uv](https://docs.astral.sh/uv/) and about 10 GB of disk. An NVIDIA card with 4 GB or more makes models in seconds; without one the worker uses the CPU.

```sh
make setup     # .env, database, dependencies, model weights (1.8 GB)
make ingest    # import the catalogue; resumable, slow on purpose to respect rate limits
make screen    # mark which photos are likely to make a good model
make cutouts   # cut the animals out of their photos for the ocean page
```

Then, in three terminals:

```sh
make api       # http://127.0.0.1:8080
make worker
make web       # http://127.0.0.1:3000
```

Open a species and choose “Build a 3D model from this photo”.

## Work on it

| Command | What it does |
| --- | --- |
| `make test` | Go, Python and type checks. Database tests create and drop their own databases. |
| `make e2e` | Browser and accessibility tests against the running stack |
| `make demo` | Recapture the README pictures. Needs ffmpeg; add `DEMO_SPECIES=<id>` of a species without a model to record a new build. |
| `make pages BASE_PATH=/repo` | Export a read-only copy for a host that only serves files, such as GitHub Pages |
| `make audit` | Fails if any stored item lacks a source, an allowed licence or its file |
| `make backup`, `make restore FILE=…` | Database dump and restore. Copy `artifacts/models/` files separately. |
| `bin/waddle withdraw-media ID` | Withdraw a photo and delete every model made from it |

```
apps/web                 Next.js site and the browser's proxy to the API
services/api             Go API, migrations, importer, maintenance commands
services/reconstruction  Python worker, benchmark, vendored TripoSR
contracts                JSON Schemas for jobs and assets
docs                     Scope, architecture, research plan, roadmap, benchmark
```

## A read-only copy

`make pages` writes the dive, every species page, the saved models and a search that runs in the browser to `apps/web/out`. It needs no server, so it cannot build new models, and it is a snapshot: export again after the catalogue changes. Photos still load from Wikimedia.

## Before you deploy

This is set up for one trusted machine. The API listens on loopback, and the web server holds the token that starts jobs, so anyone who can reach the site can queue one (a rate limit and a queue cap apply). Put authentication in front of it before exposing it further. Wikimedia also asks automated clients to give a contact address: set `HTTP_USER_AGENT` in `.env`.

## Licences

The project's own code is [MIT](LICENSE). That does not cover the pictures in `docs/media`, or the data, photos and models it downloads or makes.

TripoSR's code and weights are MIT. The IS-Net segmentation weights come from the [DIS project](https://github.com/xuebinqin/DIS) (Apache 2.0) through rembg's release files. Weights, source photos and generated models are not in this repository. Each imported record keeps its own licence, and a model made from a share-alike photo carries that photo's licence.
