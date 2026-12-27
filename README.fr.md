# Action ReDeck

<p align="center">
  <img src="mobile/assets/images/logo.png" alt="Action ReDeck" width="480">
</p>

[English](README.md)

Trouvez et modifiez les valeurs de vos jeux **solo** sur Steam Deck, depuis un
téléphone Android, pendant que vous jouez.

Un petit programme tourne sur le Deck. Le téléphone s'y associe en scannant un
QR code et lui sert d'écran : cherchez votre or, figez votre vie, activez les
cheats d'une table ou créez les vôtres. Rien n'est installé dans le jeu, et ses
fichiers ne sont jamais modifiés.

> Action ReDeck est prévu pour les jeux solo et coopératifs. Les jeux uniquement
> en ligne contre d'autres joueurs (PUBG, Counter-Strike…) sont refusés, et aucune
> option ne lève ce refus. Il ne contient rien pour contourner un anti-cheat : s'il
> trouve EasyAntiCheat ou BattlEye, il refuse d'écrire.

## Fonctions

- **Chercher** un nombre, un texte ou des octets : valeur exacte, entre deux
  valeurs, ou inconnue ; puis modifiée, inchangée, augmentée, diminuée, de
  combien.
- **Écrire** une valeur, ou la **geler**.
- **Créer un cheat** sans rien connaître au code : le Deck montre ce qui modifie
  une valeur pendant que vous jouez, et vous choisissez l'effet (ne baisse plus,
  gains multipliés, valeur fixe…).
- **Tables Cheat Engine** (`.CT`) : valeurs, pointeurs et la plupart des scripts.
- **Garder après un redémarrage** : les valeurs trouvées une fois sont retrouvées
  la fois suivante.
- **Noms des valeurs** dans beaucoup de jeux Unity, pour distinguer quatre
  compteurs d'or.
- **Plugin Decky** : installation, marche/arrêt et QR code dans le menu d'accès
  rapide, sans quitter le mode Jeu.

Fonctionne avec les jeux Windows sous Proton, 32 et 64 bits, et avec les jeux
Linux natifs lancés par Steam. Ni root, ni mot de passe, rien hors de votre
dossier personnel.

## Installation

Il faut un Steam Deck avec
[Decky Loader](https://github.com/SteamDeckHomebrew/decky-loader), un téléphone
sous Android 7 ou plus récent, et les deux sur le même réseau.

1. Installez `redeck-decky-<version>.zip` dans Decky (Paramètres → Développeur →
   Installer un plugin depuis un fichier ZIP), ouvrez le plugin, puis touchez
   **Installer Action ReDeck**.
2. Installez le fichier `.apk` sur le téléphone.
3. Lancez un jeu, activez **Action ReDeck** dans le plugin, touchez **Afficher le
   QR code** et scannez-le avec l'application.

Le [guide d'utilisation](docs/USER_GUIDE.fr.md) détaille chaque étape,
l'installation sans Decky, et que faire en cas de problème.

## Documentation

| Document | Contenu |
|---|---|
| [Guide d'utilisation](docs/USER_GUIDE.fr.md) | installation, utilisation, dépannage |
| [Tables de cheats](docs/CHEAT_TABLES.md) | ce qui est pris en charge dans les fichiers `.CT` (en anglais) |
| [Architecture](docs/ARCHITECTURE.md) | fonctionnement et raisons des choix (en anglais) |
| [API HTTP](docs/API.md) | échanges entre le Deck et ses clients (en anglais) |
| [Compilation](docs/BUILDING.md) | compiler, tester, préparer les paquets (en anglais) |
| [Contribuer](CONTRIBUTING.md) | règles d'écriture du code (en anglais) |
| [Sécurité](SECURITY.md) | ce qui est protégé, signaler un problème (en anglais) |
| [Changements](CHANGELOG.md) | historique des versions (en anglais) |

## Arborescence

| Dossier | Contenu |
|---|---|
| `cmd/redeck/` | le programme `redeck` : ligne de commande seulement |
| `internal/memory/` | moteur : recherches, lectures, écritures, modifications, pointeurs |
| `internal/cheats/` | tables de triche, assembleur et décodeur x86 |
| `internal/steam/` | processus, détection du jeu en cours |
| `internal/daemon/` | le démon et son API HTTP |
| `internal/diag/` | `redeck doctor` et `redeck selftest` |
| `internal/testtarget/` | petits programmes utilisés par les tests |
| `mobile/` | application Android, en Flutter |
| `decky/` | plugin Decky Loader |
| `packaging/`, `scripts/` | unité systemd, installation, paquets |

[Architecture](docs/ARCHITECTURE.md) décrit chaque paquet (en anglais).

## Licence et crédits

Copyright (C) 2026 gnaghi. Licence publique générale GNU, version 3 ou
ultérieure ; voir [LICENSE](LICENSE).

Le moteur de recherche vient de [memscan](https://github.com/kayon/memscan), de
kayon, qui anime aussi le plugin Decky *Reroll*. Voir [NOTICE](NOTICE).

Steam Deck est une marque de Valve Corporation. Ce projet n'est lié ni à Valve,
ni à Cheat Engine.
