import math

def volume(level):
    """Tank volume from water level in a 72-inch-diameter tank.

    >>> round(volume(1), 1)
    28303.8
    """
    return (math.pi * 5184 * level * 401.46) / 231
