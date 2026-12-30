# Security

Did you find a way to do something in Gocker that you should not be able to do? Please tell us before you tell everybody.

**How:** on GitHub open [Security → Report a vulnerability](https://github.com/boracomet/gocker/security/advisories/new). Only the people who look after Gocker can read it. Please do not open a public issue for it.

**What helps:** the version (`gocker version`), the system, the steps, and what somebody could do with it. Leave out passwords, keys and the addresses of real servers.

**What happens then:** we answer there, repair it, publish a new version and name you in the notes if you like. Gocker is not made for profit and pays no rewards.

**Which versions:** only the newest release gets repairs. The panel shows when there is a newer one and installs it with one button.

**What we do so that it does not come to that:**

- Every change runs through the tests, the Go team's list of known holes, and a scanner that looks for unchecked input. Once a week the parts that read what strangers send get random input.
- Every release says how and from which code it was built (`gh attestation verify FILE -R boracomet/gocker`) and comes with a list of all its parts, `gocker.spdx.json`. How to check a download: [Install Gocker](docs/guide/install.md).
- A hole that is repaired gets an advisory with the versions it is in, after people have had time to update.

Good to know before you report: whoever is owner or administrator of a panel, or may run apps directly on the machine, has the power of Gocker itself there. That is intended, see "Good to know" in the [README](README.md#good-to-know).

---

**Türkçe:** Bir güvenlik açığı bulduysanız herkese açık bir konu açmadan önce yukarıdaki bağlantıdan bize yazın; Türkçe de yazabilirsiniz.
