def air_temp(AirTC_Avg, AirTC_Avg_2, AirTC):
    # field names changed twice when the logger program was updated
    if AirTC_Avg is not None:
        return AirTC_Avg
    elif AirTC_Avg_2 is not None:
        return AirTC_Avg_2
    else:
        return AirTC
