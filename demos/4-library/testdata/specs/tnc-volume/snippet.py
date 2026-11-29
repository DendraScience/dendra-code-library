import math

def volume(level):
    # tank volume from water level in a 72-inch-diameter tank
    return (math.pi * 5184 * level * 401.46) / 231
