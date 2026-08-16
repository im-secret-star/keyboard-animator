from os import system as c
from time import sleep as s
while True:
    c("brightnessctl -d platform::kbd_backlight set 1")
    s(0.06)
    c("brightnessctl -d platform::kbd_backlight set 2")
    s(0.12)
    c("brightnessctl -d platform::kbd_backlight set 1")
    s(0.08)
    c("brightnessctl -d platform::kbd_backlight set 2")
    s(0.18)
    c("brightnessctl -d platform::kbd_backlight set 1")
    s(0.10)
    #c("brightnessctl -d platform::kbd_backlight set 0")
    #s(1.2)
