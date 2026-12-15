# Security Policy

## Segnalazione di una vulnerabilità

Se scopri una vulnerabilità di sicurezza in Rubrica, **non aprire una issue pubblica**.

Segnala privatamente con **Report a vulnerability** nella tab [Security](https://github.com/Comune-di-Montesilvano/Rubrica/security/advisories/new) (segnalazione privata di GitHub): visibile solo ai maintainer finché non viene risolta e pubblicata.

In alternativa, contatta l'amministrazione del Comune di Montesilvano tramite i canali istituzionali indicati su [comune.montesilvano.pe.it](https://www.comune.montesilvano.pe.it).

## Versioni supportate

Solo l'ultima versione taggata (`vX.Y.Z`) e l'immagine `latest` (ricostruita ogni notte quando ci sono patch di sicurezza) ricevono fix di sicurezza.

## Cosa aspettarsi

- Conferma di ricezione entro qualche giorno lavorativo.
- Nessun bug bounty: il progetto è software libero per la PA, non un prodotto commerciale.
- Le immagini pubblicate (`rubrica`, `rubrica-remota`) sono firmate (cosign keyless) e hanno provenance SLSA e SBOM attestati: `scripts/verify-images.sh <tag>` li verifica prima del deploy; con `VERIFY_IMAGES=true` nello stack la firma è verificata a ogni deploy e Rubrica non parte se la verifica fallisce.
- Le vulnerabilità nelle dipendenze sono monitorate automaticamente (Dependabot security updates, govulncheck, Trivy su sorgente e immagini, risultati nella tab [Security](https://github.com/Comune-di-Montesilvano/Rubrica/security)).
