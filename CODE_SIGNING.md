# Code signing policy

ChaZeum NAS is a free, MIT-licensed Windows file-sharing project maintained by [sonjeongwon-swj](https://github.com/sonjeongwon-swj). The Foundation did not approve the initial application. Reconsideration requires further independent evidence of adoption. Version 6.4.0.4 is a development candidate. The project has no confirmed production signing approval or signed 6.4.0.4 release.

## Scope and approval

The repository owner maintains the project and reviews the source and release inputs. Each production signing request requires an authorized human approver. SignPath team membership, multi-factor authentication and the release approval policy must be confirmed during onboarding. For a Foundation release, the expected publisher is the identity authorized by the Foundation. For a personally signed release, the maintainer verifies the identity and SHA-256 fingerprint of the publicly trusted code signing certificate supplied by the issuer. These are separate issuance paths.

The requested scope is the two ChaZeum desktop executables, the two role-specific installers that also supply the Windows service executable, and the unified role-selection installer. The upstream Wintun binary is distributed with its original WireGuard signature.

Release verification compares unsigned inputs with the reviewed build, validates each Authenticode signature and timestamp on Windows, checks the selected signer, and records the SHA-256 of the signed download. The final server-only acceptance test checks the server window and the running `ChaZeumNAS6Server` service separately.

Upon approval, signed release pages will carry the Foundation's attribution and the applicable signing policy. [Foundation conditions](https://signpath.org/terms) · [Privacy](PRIVACY.md) · [Release procedure](RELEASING.md)
