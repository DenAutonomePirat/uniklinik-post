### Install log for mac studio
- Create user "uniklinik_system"
    - admin
- Create user "uniklinik_kiosk"
    - normal user

- Install chrome
- Download from Blackmagic Design website

- launchd setup for auto-start on boot
- Create a plist file for the application

The launchd plist is stored in this repo as `uniklinik_post.plist`.
Copy it to `/Library/LaunchDaemons/` later when you install the service.

Example install steps:

```bash
sudo cp uniklinik_post.plist /Library/LaunchDaemons/
sudo chown root:wheel /Library/LaunchDaemons/uniklinik_post.plist
sudo chmod 644 /Library/LaunchDaemons/uniklinik_post.plist
sudo mkdir -p /var/log/uniklinik
sudo chown uniklinik_system:staff /var/log/uniklinik
sudo launchctl bootstrap system /Library/LaunchDaemons/uniklinik_post.plist
```


