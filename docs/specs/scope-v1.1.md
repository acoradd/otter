# Otter 1.1 — Spécification

La 1.1 étend la v1 (`docs/specs/scope-v1.md`, livrée en 1.0.x) sans en changer les principes : appli desktop 100 % locale, une base SQLite, Go source de vérité, « ce que tu vois est ce qui est envoyé ». Tout ce que la v1 décrit reste valable ; ce document ne décrit que ce qui s'ajoute ou change.

Les décisions d'architecture sont dans les ADR 0007 (variables dynamiques et pré-script), 0008 (dossier synchronisé avec Git) et 0009 (protocoles). En cas d'ambiguïté non couverte ici, poser la question plutôt que d'inventer.

---

## 1. Périmètre

### Inclus

1. **Variables dynamiques** : `{{$uuid}}`, `{{$timestamp}}`… calculées à chaque envoi.
2. **Script pre-request** : un script par requête, exécuté avant l'envoi, qui pose des variables.
3. **Dossier synchronisé** : un workspace peut être lié à un dossier (en général dans un dépôt Git) où Otter écrit la collection en fichiers lisibles, et relit ce qui change à côté.
4. **Autres protocoles** : GraphQL, WebSocket, SSE, gRPC.

### Hors périmètre (1.1)

- Collection runner.
- Flows d'auth dédiés (OAuth2, Digest, NTLM) : l'auth passe toujours par des headers et des variables.
- Actions Git dans Otter (commit, pull, push, branches) : elles restent dans l'outil Git de l'utilisateur.
- Synchronisation cloud, collaboration.

---

## 2. Variables dynamiques

Noms réservés, préfixés par `$`, utilisables partout où `{{var}}` l'est (URL, headers, body, champs, paramètres) :

| Variable | Valeur |
|---|---|
| `{{$uuid}}` | UUID v4 |
| `{{$timestamp}}` | secondes Unix |
| `{{$timestampMs}}` | millisecondes Unix |
| `{{$isoTimestamp}}` | date ISO 8601 UTC (`2026-12-09T10:15:30.123Z`) |
| `{{$randomInt}}` | entier de 0 à 1000 |
| `{{$randomAlphanumeric}}` | 16 caractères `[A-Za-z0-9]` |

Alias importés : `{{$guid}}` et `{{$randomUUID}}` (Postman, Bruno) → `$uuid`.

- **Calculées à l'envoi**, une fois par envoi : la même variable utilisée deux fois dans une requête a la même valeur. Chaque copie d'un envoi multiple a les siennes.
- **Aperçu** : la ligne de la variable est marquée « calculée à l'envoi », avec un exemple de valeur ; aucune alerte « variable non définie ».
- **Priorité** : une variable définie par l'utilisateur avec le même nom (`$uuid`) l'emporte (cas d'un import qui en définit une).
- **Historique et « Requête envoyée »** : montrent les valeurs réellement envoyées.
- **Génération de code / Copier en cURL** : la valeur est tirée au moment de la génération quand « Remplacer les variables » est coché ; sinon `{{$uuid}}` reste tel quel.
- `resolve` reste pur : les valeurs sont tirées par le service d'envoi et passées à `resolve` comme une couche (ADR 0007).

---

## 3. Script pre-request

- Nouvel onglet de l'éditeur de requête : **Script** devient **Scripts**, avec deux éditeurs « Avant l'envoi » et « Après la réponse ». Nouvelle colonne `request.pre_script`.
- Exécuté dans `goja`, juste avant l'envoi, avec la même limite de 2 s.

```js
req.method, req.url, req.headers, req.body   // la requête telle que résolue, en lecture seule
bru.setVar(key, value)    // variable de cet envoi uniquement (couche « script »)
bru.getVar(key)           // valeur résolue (toutes sources, dynamiques comprises)
bru.getEnvVar(key)        // environnement actif
bru.setRuntimeVar(key, value) // variable runtime persistée, comme le post-script
uuid()                    // UUID v4
console.log(...)          // console de la réponse, section « Avant l'envoi »
```

- **Modèle** : le script ne modifie pas la requête. Il pose des variables, que l'URL, les headers et le body utilisent (`"id": "{{orderId}}"`). La requête est ensuite résolue à nouveau avec cette couche, par le même chemin que l'aperçu.
- **Priorité de la couche script** : au-dessus des variables de requête, sous rien (c'est la dernière couche).
- **Aperçu** : le script ne tourne pas pendant la frappe. Les variables qu'il pose apparaissent « posée par le pré-script, calculée à l'envoi ». Un bouton « Exécuter le pré-script » dans l'aperçu permet de voir le résultat sans envoyer.
- **Erreur ou timeout** : l'envoi n'a pas lieu, la console montre l'erreur (code `PRE_SCRIPT_ERROR` / `SCRIPT_TIMEOUT`).
- **Envoi multiple** : le pré-script tourne pour chaque copie ; `bru.setVar` reste propre à la copie. `bru.setRuntimeVar` est refusé dans une rafale (ordre imprévisible).
- **Import/export** : scripts pre-request de Postman (`prerequest`) et Bruno (`before-request`) importés tels quels, avec un avertissement « à vérifier » (les API `pm.*` ne sont pas émulées) ; exportés vers les deux formats.

---

## 4. Dossier synchronisé

### Principe

Un workspace peut être **lié à un dossier**. Otter y écrit la collection en fichiers texte lisibles, et la relit quand les fichiers changent (après un `git pull`, un merge, une édition à la main). SQLite reste la source de vérité de l'appli : il sert l'arbre, la recherche, l'historique ; le dossier en est le reflet versionnable. Git n'est pas piloté par Otter.

### Format sur disque (natif Otter, sans perte)

```
<dossier>/
  otter.yml                    # nom, version du format, ordre des dossiers racine
  environments/
    dev.yml                    # variables ; les secrets sont écrits vides (« secret: true »)
  <Dossier>/
    folder.yml                 # variables, headers, ordre des enfants
    <Requête>.yml              # une requête par fichier
    <Sous-dossier>/…
```

- YAML stable : clés dans un ordre fixe, une ligne par header ou variable, pas de valeur par défaut écrite, fin de ligne `\n`, pour des diffs lisibles et des merges simples.
- Noms de fichiers dérivés des noms (caractères interdits remplacés) ; collisions suffixées. L'ordre vient de `folder.yml`, pas des noms.
- Ce qui n'est pas écrit : historique, variables runtime, valeurs des secrets, réglages réseau du workspace, état de session.
- Un `.gitignore` n'est pas nécessaire : rien de local n'est écrit dans le dossier.

### Écriture

- À chaque commande qui modifie la collection (enregistrer, créer, déplacer, renommer, supprimer), Otter réécrit les seuls fichiers concernés, de façon atomique (fichier temporaire puis renommage).

### Lecture

- Otter surveille le dossier (fsnotify). Un changement externe est relu, comparé à la base, et appliqué : requêtes ajoutées, modifiées, supprimées, déplacées. L'arbre et les onglets ouverts sont rafraîchis (`tree.changed`, `request.changed`).
- **Conflit** : une requête modifiée sur disque alors qu'elle a des changements non enregistrés dans un onglet → l'onglet propose « Garder ma version » ou « Prendre celle du disque ».
- **Fichier illisible** (marqueurs de conflit Git, YAML invalide) : ignoré, signalé dans une bannière du workspace avec le chemin ; le reste est appliqué.
- Au démarrage et à la liaison, Otter compare la base et le dossier : si le dossier a changé pendant qu'Otter était fermé, il est relu.

### Liaison

- Workspace › Réglages › **Dossier synchronisé** : choisir un dossier.
  - Dossier vide : la collection y est écrite.
  - Dossier contenant une collection Otter : elle remplace le contenu du workspace (après confirmation), ou crée un nouveau workspace (« Ouvrir un dossier » dans le sélecteur de workspaces).
- Délier : le dossier reste tel quel, le workspace redevient local.
- Indicateur dans la barre du bas : « Synchronisé avec <dossier> » ou l'erreur en cours.

---

## 5. Autres protocoles

Une requête a un **type** : `http` (défaut, v1), `graphql`, `websocket`, `sse`, `grpc` (nouvelle colonne `request.kind`). Le type se choisit à la création (menu « + ») et se voit dans l'arbre (badge à la place de la méthode). Variables, headers hérités, environnements, recherche, aperçu et dossier synchronisé s'appliquent à tous les types.

### GraphQL

- Éditeur de requête (Monaco, langage GraphQL) + éditeur de variables JSON + nom d'opération.
- Envoi en `POST` JSON (`query`, `variables`, `operationName`) par le même chemin que HTTP : aperçu, historique, scripts identiques.
- Schéma : bouton « Récupérer le schéma » (introspection), gardé en cache par requête ; autocomplétion et validation dans l'éditeur ; explorateur des types en panneau latéral.
- Import/export : body GraphQL de Postman et Bruno (aujourd'hui converti en JSON avec un avertissement).

### WebSocket

- URL `ws://` / `wss://`, headers de la poignée de main (résolus comme en HTTP), sous-protocoles.
- **Connecter / Déconnecter** ; un éditeur de message (texte ou JSON, variables résolues à l'envoi) et **Envoyer** ; messages enregistrés dans la requête, réutilisables.
- Fil des messages envoyés et reçus, horodatés, filtrables, chaque message ouvrable (JSON formaté).
- Pas d'historique persistant des messages en 1.1 : le fil vit le temps de la connexion.

### SSE

- Requête HTTP (GET par défaut) avec `Accept: text/event-stream`.
- **Se connecter / Arrêter** ; fil des événements (`event`, `id`, `data`, horodatage), chaque donnée ouvrable ; reconnexion non automatique.
- Les headers de réponse et le statut s'affichent comme en HTTP.

### gRPC

- Méthodes découvertes par **réflexion serveur** ou à partir de **fichiers `.proto`** choisis (avec leurs chemins d'import), compilés en Go sans `protoc` (`github.com/bufbuild/protocompile`).
- Choix du service et de la méthode ; message en JSON (exemple généré depuis le schéma) ; métadonnées = headers hérités.
- Appels **unaires**, **streaming serveur**, **client** et **bidirectionnel** (fil des messages comme en WebSocket).
- TLS et certificats client repris des réglages réseau du workspace.
- Statut gRPC, métadonnées de réponse et trailers affichés.

---

## 6. Données

Migrations ajoutées (append-only) :

- `request.pre_script TEXT NOT NULL DEFAULT ''`
- `request.kind TEXT NOT NULL DEFAULT 'http'` et les colonnes propres aux types (`graphql_variables`, `operation_name`, `ws_messages` en JSON, `grpc_target` en JSON…), précisées à l'étape correspondante.
- `workspace_sync` : `workspace_id`, `path`, `last_scan` (empreintes des fichiers), pour le dossier synchronisé.

Format natif d'export (`otter`) : version 2, qui ajoute ces champs ; la version 1 reste lue.

---

## 7. Plan de réalisation

Chaque étape se termine par une appli qui compile, des tests qui passent, une vérification dans l'appli et une version publiable.

1. **Variables dynamiques** : couche dynamique dans `resolve`, aperçu, envoi, envoi multiple, codegen, alias à l'import.
2. **Script pre-request** : colonne, onglet Scripts, API `req`/`bru`, couche script, exécution dans l'aperçu, console, import/export Postman et Bruno.
3. **Dossier synchronisé** : format YAML et ses tests aller-retour, écriture à chaque commande, surveillance et relecture, conflits, liaison et indicateur.
4. **GraphQL** : type de requête, éditeurs, envoi, introspection, autocomplétion, import/export.
5. **SSE** : connexion en flux, fil des événements.
6. **WebSocket** : connexion, messages, fil.
7. **gRPC** : réflexion et `.proto`, appels unaires puis streaming.
